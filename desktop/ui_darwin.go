//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework Cocoa
#include <stdlib.h>

void run_cocoa_launcher(const char *title, const char *heading, const char *db_path, const char *open_label, const char *quit_label);
void request_cocoa_quit(void);
*/
import "C"

import (
	"context"
	"runtime"
	"sync"
	"unsafe"
)

var (
	darwinOpenMu      sync.RWMutex
	darwinOpenHandler func()
)

//export goOnOpenBrowserClicked
func goOnOpenBrowserClicked() {
	darwinOpenMu.RLock()
	fn := darwinOpenHandler
	darwinOpenMu.RUnlock()
	if fn != nil {
		go fn()
	}
}

func runLauncherUI(ctx context.Context, cfg launcherConfig) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	darwinOpenMu.Lock()
	darwinOpenHandler = cfg.OpenBrowser
	darwinOpenMu.Unlock()
	defer func() {
		darwinOpenMu.Lock()
		darwinOpenHandler = nil
		darwinOpenMu.Unlock()
	}()

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			C.request_cocoa_quit()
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

	C.run_cocoa_launcher(cTitle, cHeading, cDBPath, cOpenLabel, cQuitLabel)
	return nil
}
