//go:build linux && cgo

package main

/*
#cgo pkg-config: gtk+-3.0
#include <stdlib.h>

int run_gtk_launcher(const char *title, const char *heading, const char *db_path, const char *open_label, const char *quit_label);
void request_gtk_quit(void);
*/
import "C"

import (
	"context"
	"os"
	"runtime"
	"strings"
	"sync"
	"unsafe"
)

var (
	linuxOpenMu      sync.RWMutex
	linuxOpenHandler func()
)

//export goOnOpenBrowserClicked
func goOnOpenBrowserClicked() {
	linuxOpenMu.RLock()
	fn := linuxOpenHandler
	linuxOpenMu.RUnlock()
	if fn != nil {
		go fn()
	}
}

func runLauncherUI(ctx context.Context, cfg launcherConfig) error {
	if strings.TrimSpace(os.Getenv("DISPLAY")) == "" && strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) == "" {
		return waitForSignal(ctx)
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	linuxOpenMu.Lock()
	linuxOpenHandler = cfg.OpenBrowser
	linuxOpenMu.Unlock()
	defer func() {
		linuxOpenMu.Lock()
		linuxOpenHandler = nil
		linuxOpenMu.Unlock()
	}()

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			C.request_gtk_quit()
		case <-done:
		}
	}()

	cTitle := C.CString(cfg.AppName)
	cHeading := C.CString(cfg.Heading)
	cDBPath := C.CString(cfg.DBPath)
	cOpenLabel := C.CString(cfg.OpenLabel)
	cQuitLabel := C.CString(cfg.QuitLabel)
	defer func() {
		C.free(unsafe.Pointer(cTitle))
		C.free(unsafe.Pointer(cHeading))
		C.free(unsafe.Pointer(cDBPath))
		C.free(unsafe.Pointer(cOpenLabel))
		C.free(unsafe.Pointer(cQuitLabel))
	}()

	if C.run_gtk_launcher(cTitle, cHeading, cDBPath, cOpenLabel, cQuitLabel) == 0 {
		return waitForSignal(ctx)
	}
	return nil
}
