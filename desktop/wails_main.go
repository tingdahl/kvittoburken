//go:build wails

package main

import (
	"context"
	"flag"
	"log"
	"log/slog"
	"sync"

	"bokforing/app"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type wailsDialogProvider struct {
	mu  sync.RWMutex
	ctx context.Context
}

func (d *wailsDialogProvider) SetContext(ctx context.Context) {
	d.mu.Lock()
	d.ctx = ctx
	d.mu.Unlock()
}

func (d *wailsDialogProvider) resolveContext(fallback context.Context) context.Context {
	d.mu.RLock()
	ctx := d.ctx
	d.mu.RUnlock()
	if ctx != nil {
		return ctx
	}
	return fallback
}

func (d *wailsDialogProvider) OpenFile(ctx context.Context, defaultDir string) (string, error) {
	return runtime.OpenFileDialog(d.resolveContext(ctx), runtime.OpenDialogOptions{
		Title:            "Öppna bokföringsfil",
		DefaultDirectory: defaultDir,
		Filters: []runtime.FileFilter{
			{DisplayName: "Kvittoburken (*.kvittoburken)", Pattern: "*.kvittoburken"},
		},
	})
}

func (d *wailsDialogProvider) SaveFile(ctx context.Context, defaultDir, defaultFilename string) (string, error) {
	return runtime.SaveFileDialog(d.resolveContext(ctx), runtime.SaveDialogOptions{
		Title:            "Spara bokföringsfil",
		DefaultDirectory: defaultDir,
		DefaultFilename:  defaultFilename,
		Filters: []runtime.FileFilter{
			{DisplayName: "Kvittoburken (*.kvittoburken)", Pattern: "*.kvittoburken"},
		},
	})
}

func main() {
	fileFlag := flag.String("file", "", "Path to .kvittoburken SQLite file")
	flag.Parse()

	prefsPath, err := defaultPrefsPath()
	if err != nil {
		slog.Warn("Could not resolve config directory for desktop preferences", "error", err)
	}

	dialogs := &wailsDialogProvider{}
	ctrl := NewDesktopStorageController(prefsPath, dialogs)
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

	if err := wails.Run(&options.App{
		Title:     "Kvittoburken",
		Width:     1280,
		Height:    840,
		OnStartup: dialogs.SetContext,
		AssetServer: &assetserver.Options{
			Handler: handler,
		},
	}); err != nil {
		log.Fatalf("Wails error: %v", err)
	}
}
