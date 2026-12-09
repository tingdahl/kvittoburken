//go:build !wails

package main

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
)

type osDialogProvider struct{}

func (osDialogProvider) OpenFile(ctx context.Context, defaultDir string) (string, error) {
	switch goruntime.GOOS {
	case "linux":
		if path, err := exec.LookPath("zenity"); err == nil {
			cmd := exec.CommandContext(ctx, path,
				"--file-selection",
				"--title=Öppna bokföringsfil",
				"--filename="+defaultDir+"/",
				"--file-filter=Kvittoburken (*.kvittoburken) | *.kvittoburken",
			)
			out, err := cmd.Output()
			if err != nil {
				var exitErr *exec.ExitError
				if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
					return "", nil // User cancelled
				}
				return "", err
			}
			return strings.TrimSpace(string(out)), nil
		}
		if path, err := exec.LookPath("kdialog"); err == nil {
			cmd := exec.CommandContext(ctx, path, "--getopenfilename", defaultDir, "*.kvittoburken|Kvittoburken")
			out, err := cmd.Output()
			if err != nil {
				var exitErr *exec.ExitError
				if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
					return "", nil
				}
				return "", err
			}
			return strings.TrimSpace(string(out)), nil
		}
		return "", errors.New("varken zenity eller kdialog hittades för filväljare (använd -tags=wails eller installera zenity)")
	case "darwin":
		script := `POSIX path of (choose file with prompt "Välj bokföringsfil")`
		out, err := exec.CommandContext(ctx, "osascript", "-e", script).Output()
		if err != nil {
			return "", nil
		}
		return strings.TrimSpace(string(out)), nil
	default:
		return "", errors.New("native dialogs require -tags=wails on this platform")
	}
}

func (osDialogProvider) SaveFile(ctx context.Context, defaultDir, defaultFilename string) (string, error) {
	initial := filepath.Join(defaultDir, defaultFilename)
	switch goruntime.GOOS {
	case "linux":
		if path, err := exec.LookPath("zenity"); err == nil {
			cmd := exec.CommandContext(ctx, path,
				"--file-selection",
				"--save",
				"--confirm-overwrite",
				"--title=Spara bokföringsfil",
				"--filename="+initial,
				"--file-filter=Kvittoburken (*.kvittoburken) | *.kvittoburken",
			)
			out, err := cmd.Output()
			if err != nil {
				var exitErr *exec.ExitError
				if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
					return "", nil
				}
				return "", err
			}
			return strings.TrimSpace(string(out)), nil
		}
		if path, err := exec.LookPath("kdialog"); err == nil {
			cmd := exec.CommandContext(ctx, path, "--getsavefilename", initial, "*.kvittoburken|Kvittoburken")
			out, err := cmd.Output()
			if err != nil {
				var exitErr *exec.ExitError
				if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
					return "", nil
				}
				return "", err
			}
			return strings.TrimSpace(string(out)), nil
		}
		return "", errors.New("varken zenity eller kdialog hittades för filväljare (använd -tags=wails eller installera zenity)")
	case "darwin":
		script := `POSIX path of (choose file name with prompt "Spara bokföringsfil" default name "` + defaultFilename + `")`
		out, err := exec.CommandContext(ctx, "osascript", "-e", script).Output()
		if err != nil {
			return "", nil
		}
		return strings.TrimSpace(string(out)), nil
	default:
		return "", errors.New("native dialogs require -tags=wails on this platform")
	}
}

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
