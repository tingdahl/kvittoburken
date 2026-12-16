//go:build linux && cgo

package main

/*
#cgo pkg-config: gtk+-3.0
#include <stdlib.h>

int run_gtk_launcher(const char *title, const char *heading, const char *db_path, const char *open_label, const char *move_label, const char *switch_label, const char *quit_label);
int prompt_gtk_missing_db(const char *missing_path, const char *default_path, char **chosen_path_out);
void show_gtk_error(const char *msg);
void request_gtk_quit(void);
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"unsafe"
)

var (
	linuxUIMu          sync.RWMutex
	linuxOpenHandler   func()
	linuxMoveHandler   func(string) (string, error)
	linuxSwitchHandler func(string) (string, error)
)

//export goOnOpenBrowserClicked
func goOnOpenBrowserClicked() {
	linuxUIMu.RLock()
	fn := linuxOpenHandler
	linuxUIMu.RUnlock()
	if fn != nil {
		go fn()
	}
}

func invokeLinuxDBAction(cPath *C.char, cErrOut **C.char, fn func(string) (string, error)) *C.char {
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
	linuxUIMu.RLock()
	fn := linuxMoveHandler
	linuxUIMu.RUnlock()
	return invokeLinuxDBAction(cPath, cErrOut, fn)
}

//export goOnOpenDatabase
func goOnOpenDatabase(cPath *C.char, cErrOut **C.char) *C.char {
	linuxUIMu.RLock()
	fn := linuxSwitchHandler
	linuxUIMu.RUnlock()
	return invokeLinuxDBAction(cPath, cErrOut, fn)
}

func hasLinuxDisplay() bool {
	return strings.TrimSpace(os.Getenv("DISPLAY")) != "" || strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != ""
}

func promptMissingDatabase(missingPath, defaultPath string) (missingDBAction, string, error) {
	if !hasLinuxDisplay() {
		return missingDBActionQuit, "", fmt.Errorf("configured database %q does not exist and no display is available", missingPath)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	cMissing := C.CString(missingPath)
	cDefault := C.CString(defaultPath)
	defer func() {
		C.free(unsafe.Pointer(cMissing))
		C.free(unsafe.Pointer(cDefault))
	}()

	var cChosen *C.char
	rc := C.prompt_gtk_missing_db(cMissing, cDefault, &cChosen)
	if cChosen != nil {
		defer C.free(unsafe.Pointer(cChosen))
	}

	switch rc {
	case 1:
		return missingDBActionLocate, C.GoString(cChosen), nil
	case 2:
		return missingDBActionCreateDefault, "", nil
	case 0:
		return missingDBActionQuit, "", nil
	default:
		return missingDBActionQuit, "", errors.New("failed to initialize GTK dialog")
	}
}

func showStartupError(msg string) {
	if !hasLinuxDisplay() {
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	cMsg := C.CString(msg)
	defer C.free(unsafe.Pointer(cMsg))
	C.show_gtk_error(cMsg)
}

func runLauncherUI(ctx context.Context, cfg launcherConfig) error {
	if !hasLinuxDisplay() {
		return waitForSignal(ctx)
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	linuxUIMu.Lock()
	linuxOpenHandler = cfg.OpenBrowser
	linuxMoveHandler = cfg.MoveDatabase
	linuxSwitchHandler = cfg.OpenDatabase
	linuxUIMu.Unlock()
	defer func() {
		linuxUIMu.Lock()
		linuxOpenHandler = nil
		linuxMoveHandler = nil
		linuxSwitchHandler = nil
		linuxUIMu.Unlock()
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

	if C.run_gtk_launcher(cTitle, cHeading, cDBPath, cOpenLabel, cMoveLabel, cSwitchLabel, cQuitLabel) == 0 {
		return waitForSignal(ctx)
	}
	return nil
}
