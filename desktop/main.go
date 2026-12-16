package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"bokforing/app"
	"bokforing/companies"
)

const preferredLocalAddr = "127.0.0.1:18432"

func listenLocalLoopback() (net.Listener, error) {
	return listenLocalLoopbackWithPreferred(preferredLocalAddr)
}

func listenLocalLoopbackWithPreferred(preferred string) (net.Listener, error) {
	if ln, err := net.Listen("tcp", preferred); err == nil {
		return ln, nil
	}
	return net.Listen("tcp", "127.0.0.1:0")
}

func resolveOrPromptStartupDB(fileFlag string, noUI bool) (string, bool, error) {
	res, err := resolveStartupDBPath(fileFlag)
	if err != nil {
		return "", false, err
	}
	if res.MissingSavedPath == "" {
		return res.Path, true, nil
	}
	if noUI {
		return "", false, fmt.Errorf("configured database file does not exist: %s (restore the file or pass --file)", res.MissingSavedPath)
	}

	for {
		action, chosenPath, promptErr := promptMissingDatabase(res.MissingSavedPath, res.DefaultPath)
		if promptErr != nil {
			return "", false, promptErr
		}
		switch action {
		case missingDBActionQuit:
			return "", false, nil
		case missingDBActionCreateDefault:
			if saveErr := saveDesktopConfig(desktopConfig{DBPath: res.DefaultPath}); saveErr != nil {
				showStartupError(saveErr.Error())
				continue
			}
			return res.DefaultPath, true, nil
		case missingDBActionLocate:
			if valErr := validateExistingSQLiteDB(chosenPath); valErr != nil {
				showStartupError(valErr.Error())
				continue
			}
			if saveErr := saveDesktopConfig(desktopConfig{DBPath: chosenPath}); saveErr != nil {
				showStartupError(saveErr.Error())
				continue
			}
			return chosenPath, true, nil
		}
	}
}

func writeLaunchURLAtomically(path string, launchURL string) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".launch-url-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(launchURL + "\n"); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func main() {
	fileFlag := flag.String("file", "", "Optional override path to SQLite database file")
	noBrowser := flag.Bool("no-browser", false, "Do not automatically open the system browser")
	noUI := flag.Bool("no-ui", false, "Run without the desktop launcher window")
	listenFlag := flag.String("listen", "", "Optional loopback listen address (e.g. 127.0.0.1:0 or 127.0.0.1:18432)")
	launchURLFileFlag := flag.String("launch-url-file", "", "Optional path to write the authenticated launch URL")
	flag.Parse()

	dbPath, proceed, err := resolveOrPromptStartupDB(*fileFlag, *noUI)
	if err != nil {
		log.Fatalf("Failed to resolve storage database: %v", err)
	}
	if !proceed {
		return
	}

	storageMgr, err := newDesktopStorageManager(dbPath)
	if err != nil {
		log.Fatalf("Failed to initialize storage database: %v", err)
	}
	defer storageMgr.Close()
	slog.Info("Using local SQLite database", "path", storageMgr.Path())

	innerHandler, err := app.BuildHandler(app.Options{
		Mode:     app.ModeDesktopLocal,
		StaticFS: getStaticFS(),
	})
	if err != nil {
		log.Fatalf("Failed to build local application handler: %v", err)
	}

	launchToken, err := generateLaunchToken()
	if err != nil {
		log.Fatalf("Failed to generate launch session token: %v", err)
	}

	var ln net.Listener
	if *listenFlag != "" {
		ln, err = net.Listen("tcp", *listenFlag)
	} else {
		ln, err = listenLocalLoopback()
	}
	if err != nil {
		log.Fatalf("Failed to listen on loopback: %v", err)
	}

	origin := fmt.Sprintf("http://%s", ln.Addr().String())
	launchURL := fmt.Sprintf("%s%s?token=%s", origin, localAuthPath, launchToken)
	handler := wrapLocalSessionGate(launchToken, origin, innerHandler)

	if *launchURLFileFlag != "" {
		if err := writeLaunchURLAtomically(*launchURLFileFlag, launchURL); err != nil {
			log.Fatalf("Failed to write launch URL file: %v", err)
		}
	}

	slog.Info("Kvittoburken desktop server listening", "origin", origin)

	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serveErrCh := make(chan error, 1)
	go func() {
		err := srv.Serve(ln)
		if err != nil && err != http.ErrServerClosed {
			serveErrCh <- err
		}
		close(serveErrCh)
	}()

	stopMaintenance := startDesktopMaintenance(
		ctx,
		desktopMaintenanceInterval,
		storageMgr.RunWithReadLock(companies.RunMaintenance),
	)
	defer stopMaintenance()

	if !*noBrowser {
		openBrowserURL(launchURL)
	}

	go func() {
		if err, ok := <-serveErrCh; ok && err != nil {
			slog.Error("HTTP server failed", "error", err)
			stop()
		}
	}()

	if *noUI {
		_ = waitForSignal(ctx)
	} else if err := runLauncherUI(ctx, launcherConfig{
		AppName:     "Kvittoburken",
		Heading:     "Kvittoburken körs lokalt",
		DBPath:      storageMgr.Path(),
		OpenLabel:   "Öppna i webbläsaren",
		MoveLabel:   "Flytta…",
		SwitchLabel: "Öppna annan…",
		QuitLabel:   "Avsluta",
		OpenBrowser: func() {
			openBrowserURL(launchURL)
		},
		MoveDatabase: func(destPath string) (string, error) {
			return storageMgr.MoveDatabase(ctx, destPath)
		},
		OpenDatabase: func(targetPath string) (string, error) {
			return storageMgr.OpenDatabase(ctx, targetPath)
		},
	}); err != nil {
		slog.Warn("Launcher UI exited with error", "error", err)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}
