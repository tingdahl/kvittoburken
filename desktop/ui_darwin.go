//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework Cocoa
#include <stdlib.h>

void run_cocoa_launcher(const char *title, const char *heading, const char *db_path, const char *open_label, const char *move_label, const char *switch_label, const char *quit_label);
int prompt_cocoa_missing_db(const char *missing_path, const char *default_path, char **chosen_path_out);
void show_cocoa_error(const char *msg);
void request_cocoa_quit(void);
*/
import "C"

import (
	"context"
	"runtime"
	"sync"
	"unsafe"
)

// Lock the OS thread for Cocoa UI
func init() {
	runtime.LockOSThread()
}

var (
	darwinUIMu          sync.RWMutex
	darwinOpenHandler   func()
	darwinMoveHandler   func(string) (string, error)
	darwinSwitchHandler func(string) (string, error)
)

//export goOnOpenBrowserClicked
func goOnOpenBrowserClicked() {
	darwinUIMu.RLock()
	fn := darwinOpenHandler
	darwinUIMu.RUnlock()
	if fn != nil {
		go fn()
	}
}

func invokeDarwinDBAction(cPath *C.char, cErrOut **C.char, fn func(string) (string, error)) *C.char {
	if cErrOut != nil {
		*cErrOut = nil
	}
	if fn == nil {
		if cErrOut != nil {
			*cErrOut = C.CString("Åtgärden stöds inte i detta läge")
		}
		return nil
	}
	newPath, err := fn(C.GoString(cPath))
	if err != nil {
		if cErrOut != nil {
			*cErrOut = C.CString(err.Error())
		}
		return nil
	}
	return C.CString(newPath)
}

//export goOnMoveDatabase
func goOnMoveDatabase(cPath *C.char, cErrOut **C.char) *C.char {
	darwinUIMu.RLock()
	fn := darwinMoveHandler
	darwinUIMu.RUnlock()
	return invokeDarwinDBAction(cPath, cErrOut, fn)
}

//export goOnOpenDatabase
func goOnOpenDatabase(cPath *C.char, cErrOut **C.char) *C.char {
	darwinUIMu.RLock()
	fn := darwinSwitchHandler
	darwinUIMu.RUnlock()
	return invokeDarwinDBAction(cPath, cErrOut, fn)
}

func promptMissingDatabase(missingPath, defaultPath string) (missingDBAction, string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	cMissing := C.CString(missingPath)
	cDefault := C.CString(defaultPath)
	defer func() {
		C.free(unsafe.Pointer(cMissing))
		C.free(unsafe.Pointer(cDefault))
	}()

	var cChosen *C.char
	rc := C.prompt_cocoa_missing_db(cMissing, cDefault, &cChosen)
	if cChosen != nil {
		defer C.free(unsafe.Pointer(cChosen))
	}

	switch rc {
	case 1:
		return missingDBActionLocate, C.GoString(cChosen), nil
	case 2:
		return missingDBActionCreateDefault, "", nil
	default:
		return missingDBActionQuit, "", nil
	}
}

func showStartupError(msg string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	cMsg := C.CString(msg)
	defer C.free(unsafe.Pointer(cMsg))
	C.show_cocoa_error(cMsg)
}

func runLauncherUI(ctx context.Context, cfg launcherConfig) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	darwinUIMu.Lock()
	darwinOpenHandler = cfg.OpenBrowser
	darwinMoveHandler = cfg.MoveDatabase
	darwinSwitchHandler = cfg.OpenDatabase
	darwinUIMu.Unlock()
	defer func() {
		darwinUIMu.Lock()
		darwinOpenHandler = nil
		darwinMoveHandler = nil
		darwinSwitchHandler = nil
		darwinUIMu.Unlock()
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
	cMoveLabel := C.CString(cfg.MoveLabel)
	cSwitchLabel := C.CString(cfg.SwitchLabel)
	cQuitLabel := C.CString(cfg.QuitLabel)
	defer func() {
		C.free(unsafe.Pointer(cTitle))
		C.free(unsafe.Pointer(cHeading))
		C.free(unsafe.Pointer(cDBPath))
		C.free(unsafe.Pointer(cOpenLabel))
		C.free(unsafe.Pointer(cMoveLabel))
		C.free(unsafe.Pointer(cSwitchLabel))
		C.free(unsafe.Pointer(cQuitLabel))
	}()

	C.run_cocoa_launcher(cTitle, cHeading, cDBPath, cOpenLabel, cMoveLabel, cSwitchLabel, cQuitLabel)
	return nil
}
