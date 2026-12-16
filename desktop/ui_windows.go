//go:build windows

package main

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	comdlg32 = windows.NewLazySystemDLL("comdlg32.dll")

	procRegisterClassExW  = user32.NewProc("RegisterClassExW")
	procCreateWindowExW   = user32.NewProc("CreateWindowExW")
	procShowWindow        = user32.NewProc("ShowWindow")
	procUpdateWindow      = user32.NewProc("UpdateWindow")
	procDestroyWindow     = user32.NewProc("DestroyWindow")
	procGetMessageW       = user32.NewProc("GetMessageW")
	procTranslateMessage  = user32.NewProc("TranslateMessage")
	procDispatchMessageW  = user32.NewProc("DispatchMessageW")
	procPostQuitMessage   = user32.NewProc("PostQuitMessage")
	procPostMessageW      = user32.NewProc("PostMessageW")
	procDefWindowProcW    = user32.NewProc("DefWindowProcW")
	procGetSystemMetrics  = user32.NewProc("GetSystemMetrics")
	procLoadCursorW       = user32.NewProc("LoadCursorW")
	procSendMessageW      = user32.NewProc("SendMessageW")
	procSetWindowTextW    = user32.NewProc("SetWindowTextW")
	procMessageBoxW       = user32.NewProc("MessageBoxW")
	procGetStockObject    = gdi32.NewProc("GetStockObject")
	procGetModuleHandleW  = kernel32.NewProc("GetModuleHandleW")
	procGetOpenFileNameW  = comdlg32.NewProc("GetOpenFileNameW")
	procGetSaveFileNameW  = comdlg32.NewProc("GetSaveFileNameW")
)

const (
	wsOverlapped  = 0x00000000
	wsCaption     = 0x00C00000
	wsSysMenu     = 0x00080000
	wsMinimizeBox = 0x00020000
	wsVisible     = 0x10000000
	wsChild       = 0x40000000
	wsTabStop     = 0x00010000

	ssLeft         = 0x00000000
	ssPathEllipsis = 0x00004000

	bsPushButton    = 0x00000000
	bsDefPushButton = 0x00000001

	wmDestroy = 0x0002
	wmClose   = 0x0010
	wmSetFont = 0x0030
	wmCommand = 0x0111

	bnClicked = 0

	colorBtnFace   = 15
	idcArrow       = 32512
	defaultGuiFont = 17
	smCxScreen     = 0
	smCyScreen     = 1

	mbOk          = 0x00000000
	mbYesNoCancel = 0x00000003
	mbIconError   = 0x00000010
	mbIconWarning = 0x00000030
	idYes         = 6
	idNo          = 7

	ofnOverwritePrompt = 0x00000002
	ofnNoChangeDir     = 0x00000008
	ofnPathMustExist   = 0x00000800
	ofnFileMustExist   = 0x00001000

	cmdIDOpen   = 101
	cmdIDQuit   = 102
	cmdIDMove   = 103
	cmdIDSwitch = 104
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type point struct {
	x int32
	y int32
}

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
}

type openFileNameW struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	Flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        uintptr
	dwReserved        uint32
	FlagsEx           uint32
}

func buildWinFilterUTF16(pairs ...string) []uint16 {
	var out []uint16
	for _, s := range pairs {
		out = append(out, utf16.Encode([]rune(s))...)
		out = append(out, 0)
	}
	out = append(out, 0)
	return out
}

func showMessageBox(hwnd uintptr, title, text string, flags uintptr) uintptr {
	titlePtr, _ := windows.UTF16PtrFromString(title)
	textPtr, _ := windows.UTF16PtrFromString(text)
	ret, _, _ := procMessageBoxW.Call(hwnd, uintptr(unsafe.Pointer(textPtr)), uintptr(unsafe.Pointer(titlePtr)), flags)
	return ret
}

func showFileDialog(hwnd uintptr, save bool, title, initialPath string) (string, bool) {
	buf := make([]uint16, 4096)
	var initDirPtr *uint16
	if initialPath != "" {
		dir := filepath.Dir(initialPath)
		if dir != "" && dir != "." {
			initDirPtr, _ = windows.UTF16PtrFromString(dir)
		}
		if save {
			base := filepath.Base(initialPath)
			copy(buf, utf16.Encode([]rune(base)))
		}
	}

	filter := buildWinFilterUTF16(
		"SQLite-databaser (*.db)", "*.db",
		"Alla filer (*.*)", "*.*",
	)
	titlePtr, _ := windows.UTF16PtrFromString(title)
	defExtPtr, _ := windows.UTF16PtrFromString("db")

	flags := uint32(ofnPathMustExist | ofnNoChangeDir)
	proc := procGetOpenFileNameW
	if save {
		flags |= ofnOverwritePrompt
		proc = procGetSaveFileNameW
	} else {
		flags |= ofnFileMustExist
	}

	ofn := openFileNameW{
		lStructSize:     uint32(unsafe.Sizeof(openFileNameW{})),
		hwndOwner:       hwnd,
		lpstrFilter:     &filter[0],
		nFilterIndex:    1,
		lpstrFile:       &buf[0],
		nMaxFile:        uint32(len(buf)),
		lpstrInitialDir: initDirPtr,
		lpstrTitle:      titlePtr,
		Flags:           flags,
		lpstrDefExt:     defExtPtr,
	}

	ret, _, _ := proc.Call(uintptr(unsafe.Pointer(&ofn)))
	if ret == 0 {
		return "", false
	}
	return windows.UTF16ToString(buf), true
}

func showStartupError(msg string) {
	showMessageBox(0, "Kvittoburken", msg, mbOk|mbIconError)
}

func promptMissingDatabase(missingPath, defaultPath string) (missingDBAction, string, error) {
	text := fmt.Sprintf(
		"Databasfilen kunde inte hittas:\n%s\n\n"+
			"• Ja: Välj en befintlig eller flyttad databasfil\n"+
			"• Nej: Skapa en ny databas på standardplatsen (%s)\n"+
			"• Avbryt: Avsluta Kvittoburken",
		missingPath, defaultPath,
	)

	for {
		resp := showMessageBox(0, "Kvittoburken – Databas saknas", text, mbYesNoCancel|mbIconWarning)
		switch resp {
		case idYes:
			if chosen, ok := showFileDialog(0, false, "Välj befintlig databas", missingPath); ok {
				return missingDBActionLocate, chosen, nil
			}
		case idNo:
			return missingDBActionCreateDefault, "", nil
		default:
			return missingDBActionQuit, "", nil
		}
	}
}

var (
	winOpenMu      sync.RWMutex
	winOpenHandler func()
)

func runLauncherUI(ctx context.Context, cfg launcherConfig) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	winOpenMu.Lock()
	winOpenHandler = cfg.OpenBrowser
	winOpenMu.Unlock()
	defer func() {
		winOpenMu.Lock()
		winOpenHandler = nil
		winOpenMu.Unlock()
	}()

	hInstance, _, _ := procGetModuleHandleW.Call(0)
	hCursor, _, _ := procLoadCursorW.Call(0, uintptr(idcArrow))
	hFont, _, _ := procGetStockObject.Call(uintptr(defaultGuiFont))

	className, err := windows.UTF16PtrFromString("KvittoburkenLauncherWnd")
	if err != nil {
		return err
	}
	titlePtr, err := windows.UTF16PtrFromString(cfg.AppName)
	if err != nil {
		return err
	}

	currentDBPath := cfg.DBPath
	var pathLabelHWND uintptr
	var statusLabelHWND uintptr

	setChildText := func(target uintptr, text string) {
		if target == 0 {
			return
		}
		ptr, _ := windows.UTF16PtrFromString(text)
		_, _, _ = procSetWindowTextW.Call(target, uintptr(unsafe.Pointer(ptr)))
	}

	wndProc := syscall.NewCallback(func(hwnd, msg, wParam, lParam uintptr) uintptr {
		switch msg {
		case wmCommand:
			cmdID := wParam & 0xFFFF
			notify := (wParam >> 16) & 0xFFFF
			if notify == bnClicked {
				switch cmdID {
				case cmdIDOpen:
					winOpenMu.RLock()
					fn := winOpenHandler
					winOpenMu.RUnlock()
					if fn != nil {
						go fn()
					}
					return 0
				case cmdIDMove:
					if cfg.MoveDatabase != nil {
						if chosen, ok := showFileDialog(hwnd, true, "Flytta eller byt namn på databas", currentDBPath); ok {
							newPath, moveErr := cfg.MoveDatabase(chosen)
							if moveErr != nil {
								showMessageBox(hwnd, cfg.AppName, moveErr.Error(), mbOk|mbIconError)
							} else {
								currentDBPath = newPath
								setChildText(pathLabelHWND, newPath)
								setChildText(statusLabelHWND, "Databasen flyttad. Ladda om fliken i webbläsaren vid behov.")
							}
						}
					}
					return 0
				case cmdIDSwitch:
					if cfg.OpenDatabase != nil {
						if chosen, ok := showFileDialog(hwnd, false, "Öppna befintlig databas", currentDBPath); ok {
							newPath, openErr := cfg.OpenDatabase(chosen)
							if openErr != nil {
								showMessageBox(hwnd, cfg.AppName, openErr.Error(), mbOk|mbIconError)
							} else {
								currentDBPath = newPath
								setChildText(pathLabelHWND, newPath)
								setChildText(statusLabelHWND, "Databasen bytt. Ladda om fliken i webbläsaren vid behov.")
							}
						}
					}
					return 0
				case cmdIDQuit:
					_, _, _ = procDestroyWindow.Call(hwnd)
					return 0
				}
			}
		case wmClose:
			_, _, _ = procDestroyWindow.Call(hwnd)
			return 0
		case wmDestroy:
			_, _, _ = procPostQuitMessage.Call(0)
			return 0
		}
		ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
		return ret
	})

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   wndProc,
		hInstance:     hInstance,
		hCursor:       hCursor,
		hbrBackground: uintptr(colorBtnFace + 1),
		lpszClassName: className,
	}
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	const (
		winWidth  = 480
		winHeight = 235
	)
	screenW, _, _ := procGetSystemMetrics.Call(uintptr(smCxScreen))
	screenH, _, _ := procGetSystemMetrics.Call(uintptr(smCyScreen))
	posX := int32(0)
	posY := int32(0)
	if screenW > winWidth {
		posX = int32(screenW-winWidth) / 2
	}
	if screenH > winHeight {
		posY = int32(screenH-winHeight) / 2
	}

	style := uintptr(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox)
	hwnd, _, createErr := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(titlePtr)),
		style,
		uintptr(posX),
		uintptr(posY),
		uintptr(winWidth),
		uintptr(winHeight),
		0,
		0,
		hInstance,
		0,
	)
	if hwnd == 0 {
		return createErr
	}

	createChild := func(ctrlClass, text string, ctrlStyle, x, y, w, h, id uintptr) uintptr {
		clsPtr, _ := windows.UTF16PtrFromString(ctrlClass)
		txtPtr, _ := windows.UTF16PtrFromString(text)
		child, _, _ := procCreateWindowExW.Call(
			0,
			uintptr(unsafe.Pointer(clsPtr)),
			uintptr(unsafe.Pointer(txtPtr)),
			uintptr(wsChild|wsVisible)|ctrlStyle,
			x, y, w, h,
			hwnd,
			id,
			hInstance,
			0,
		)
		if child != 0 && hFont != 0 {
			_, _, _ = procSendMessageW.Call(child, wmSetFont, hFont, 1)
		}
		return child
	}

	moveLabel := cfg.MoveLabel
	if moveLabel == "" {
		moveLabel = "Flytta…"
	}
	switchLabel := cfg.SwitchLabel
	if switchLabel == "" {
		switchLabel = "Öppna annan…"
	}

	createChild("STATIC", cfg.Heading, ssLeft, 20, 18, 425, 22, 0)
	pathLabelHWND = createChild("STATIC", cfg.DBPath, ssLeft|ssPathEllipsis, 20, 44, 425, 22, 0)
	createChild("BUTTON", moveLabel, bsPushButton|wsTabStop, 20, 74, 110, 28, cmdIDMove)
	createChild("BUTTON", switchLabel, bsPushButton|wsTabStop, 140, 74, 130, 28, cmdIDSwitch)
	statusLabelHWND = createChild("STATIC", "", ssLeft, 20, 110, 425, 20, 0)
	createChild("BUTTON", cfg.OpenLabel, bsDefPushButton|wsTabStop, 165, 144, 165, 32, cmdIDOpen)
	createChild("BUTTON", cfg.QuitLabel, bsPushButton|wsTabStop, 340, 144, 105, 32, cmdIDQuit)

	_, _, _ = procShowWindow.Call(hwnd, uintptr(windows.SW_SHOWNORMAL))
	_, _, _ = procUpdateWindow.Call(hwnd)

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_, _, _ = procPostMessageW.Call(hwnd, wmClose, 0, 0)
		case <-done:
		}
	}()

	var m winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	return nil
}
