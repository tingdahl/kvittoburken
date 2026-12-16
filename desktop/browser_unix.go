//go:build !windows

package main

import (
	"os/exec"
	goruntime "runtime"
)

func openBrowserURL(url string) {
	switch goruntime.GOOS {
	case "darwin":
		_ = exec.Command("open", url).Start()
	default:
		_ = exec.Command("xdg-open", url).Start()
	}
}
