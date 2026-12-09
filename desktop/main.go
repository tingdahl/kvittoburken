//go:build !wails

package main

import (
	"flag"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"bokforing/app"
)

func main() {
	fileFlag := flag.String("file", "", "Path to .kvittoburken SQLite file")
	noBrowser := flag.Bool("no-browser", false, "Do not automatically open the system browser")
	flag.Parse()

	prefsPath, err := defaultPrefsPath()
	if err != nil {
		slog.Warn("Could not resolve config directory for desktop preferences", "error", err)
	}

	ctrl := NewDesktopStorageController(prefsPath, osDialogProvider{})
	defer func() { _ = ctrl.Close() }()

	if err := ctrl.InitFromArgsAndPrefs(*fileFlag); err != nil {
		log.Fatalf("Failed to initialize storage file: %v", err)
	}

	handler, err := app.BuildHandler(app.Options{
		Mode:         app.ModeDesktopLocal,
		StaticFS:     getStaticFS(),
		LocalStorage: ctrl,
	})
	if err != nil {
		log.Fatalf("Failed to build local application handler: %v", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatalf("Failed to listen on loopback: %v", err)
	}

	url := fmt.Sprintf("http://%s/", ln.Addr().String())
	slog.Info("Kvittoburken desktop dev runtime listening", "url", url)

	if !*noBrowser {
		openBrowserURL(url)
	}

	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		_ = srv.Close()
	}()

	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		log.Fatalf("Server failed: %v", err)
	}
}
