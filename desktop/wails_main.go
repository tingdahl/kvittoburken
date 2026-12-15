//go:build wails

package main

import (
	"flag"
	"log"
	"log/slog"

	"bokforing/app"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

func main() {
	fileFlag := flag.String("file", "", "Optional override path to SQLite database file")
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

	if err := wails.Run(&options.App{
		Title:  "Kvittoburken",
		Width:  1280,
		Height: 840,
		AssetServer: &assetserver.Options{
			Handler: handler,
		},
	}); err != nil {
		log.Fatalf("Wails error: %v", err)
	}
}
