//go:build windows

package main

import (
	"context"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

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
	procGetStockObject    = gdi32.NewProc("GetStockObject")
	procGetModuleHandleW  = kernel32.NewProc("GetModuleHandleW")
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

	colorBtnFace    = 15
	idcArrow        = 32512
	defaultGuiFont  = 17
	smCxScreen      = 0
	smCyScreen      = 1

	cmdIDOpen = 101
	cmdIDQuit = 102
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
		winWidth  = 460
		winHeight = 195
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

	createChild := func(ctrlClass, text string, ctrlStyle, x, y, w, h, id uintptr) {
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
	}

	createChild("STATIC", cfg.Heading, ssLeft, 20, 20, 405, 22, 0)
	createChild("STATIC", cfg.DBPath, ssLeft|ssPathEllipsis, 20, 48, 405, 22, 0)
	createChild("BUTTON", cfg.OpenLabel, bsDefPushButton|wsTabStop, 145, 102, 165, 32, cmdIDOpen)
	createChild("BUTTON", cfg.QuitLabel, bsPushButton|wsTabStop, 320, 102, 105, 32, cmdIDQuit)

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
