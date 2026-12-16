//go:build windows

package main

import (
	"log/slog"

	"golang.org/x/sys/windows"
)

func openBrowserURL(url string) {
	verbPtr, err := windows.UTF16PtrFromString("open")
	if err != nil {
		slog.Warn("Failed to encode open verb", "error", err)
		return
	}
	urlPtr, err := windows.UTF16PtrFromString(url)
	if err != nil {
		slog.Warn("Failed to encode URL", "error", err)
		return
	}
	if err := windows.ShellExecute(0, verbPtr, urlPtr, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		slog.Warn("Failed to open default browser", "error", err)
	}
}
