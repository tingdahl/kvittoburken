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
	"os/exec"
	"os/signal"
	goruntime "runtime"
	"syscall"
	"time"

	"bokforing/app"
)

func openBrowserURL(url string) {
	switch goruntime.GOOS {
	case "linux":
		_ = exec.Command("xdg-open", url).Start()
	case "darwin":
		_ = exec.Command("open", url).Start()
	case "windows":
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	}
}

func main() {
	fileFlag := flag.String("file", "", "Optional override path to SQLite database file")
	noBrowser := flag.Bool("no-browser", false, "Do not automatically open the system browser")
	flag.Parse()

	dbPath, cleanup, err := initDesktopStorage(*fileFlag)
	if err != nil {
		log.Fatalf("Failed to initialize storage database: %v", err)
	}
	defer cleanup()
	slog.Info("Using local SQLite database", "path", dbPath)

	handler, err := app.BuildHandler(app.Options{
		Mode:     app.ModeDesktopLocal,
		StaticFS: getStaticFS(),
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
