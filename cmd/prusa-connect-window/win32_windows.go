//go:build windows

package main

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// golang.org/x/sys/windows has no window or taskbar functions, so the ones
// this program uses are declared here.
var (
	user32  = windows.NewLazySystemDLL("user32.dll")
	shell32 = windows.NewLazySystemDLL("shell32.dll")

	procRegisterClassEx                = user32.NewProc("RegisterClassExW")
	procCreateWindowEx                 = user32.NewProc("CreateWindowExW")
	procDefWindowProc                  = user32.NewProc("DefWindowProcW")
	procDestroyWindow                  = user32.NewProc("DestroyWindow")
	procPostQuitMessage                = user32.NewProc("PostQuitMessage")
	procGetMessage                     = user32.NewProc("GetMessageW")
	procTranslateMessage               = user32.NewProc("TranslateMessage")
	procDispatchMessage                = user32.NewProc("DispatchMessageW")
	procPostMessage                    = user32.NewProc("PostMessageW")
	procRegisterWindowMessage          = user32.NewProc("RegisterWindowMessageW")
	procFindWindow                     = user32.NewProc("FindWindowW")
	procGetWindowText                  = user32.NewProc("GetWindowTextW")
	procSetForegroundWindow            = user32.NewProc("SetForegroundWindow")
	procAllowSetForegroundWindow       = user32.NewProc("AllowSetForegroundWindow")
	procShowWindow                     = user32.NewProc("ShowWindow")
	procIsIconic                       = user32.NewProc("IsIconic")
	procCreatePopupMenu                = user32.NewProc("CreatePopupMenu")
	procDestroyMenu                    = user32.NewProc("DestroyMenu")
	procAppendMenu                     = user32.NewProc("AppendMenuW")
	procSetMenuDefaultItem             = user32.NewProc("SetMenuDefaultItem")
	procTrackPopupMenuEx               = user32.NewProc("TrackPopupMenuEx")
	procGetSystemMetrics               = user32.NewProc("GetSystemMetrics")
	procSetProcessDPIAware             = user32.NewProc("SetProcessDPIAware")
	procCreateIconFromResourceEx       = user32.NewProc("CreateIconFromResourceEx")
	procShellNotifyIcon                = shell32.NewProc("Shell_NotifyIconW")
	errNoIcon                    error = windows.ERROR_INVALID_DATA
)

const (
	wmDestroy       = 0x0002
	wmClose         = 0x0010
	wmQueryEnd      = 0x0011
	wmEndSession    = 0x0016
	wmContextMenu   = 0x007B
	wmUser          = 0x0400
	wmApp           = 0x8000
	ninSelect       = wmUser
	ninKeySelect    = wmUser + 1
	nimAdd          = 0
	nimModify       = 1
	nimDelete       = 2
	nimSetVersion   = 4
	nifMessage      = 0x01
	nifIcon         = 0x02
	nifTip          = 0x04
	nifShowTip      = 0x80
	notifyVersion   = 4
	mfGrayed        = 0x0001
	mfChecked       = 0x0008
	mfSeparator     = 0x0800
	tpmRightButton  = 0x0002
	tpmReturnCmd    = 0x0100
	smSmallIconWide = 49
	swRestore       = 9
	iconVersion     = 0x00030000
	anyProcess      = 0xFFFFFFFF
	textLimit       = 512
)

type windowClass struct {
	size       uint32
	style      uint32
	procedure  uintptr
	classExtra int32
	extra      int32
	instance   windows.Handle
	icon       windows.Handle
	cursor     windows.Handle
	background windows.Handle
	menuName   *uint16
	className  *uint16
	smallIcon  windows.Handle
}

type point struct{ x, y int32 }

type message struct {
	window  windows.HWND
	id      uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	cursor  point
	private uint32
}

// notifyIconData is NOTIFYICONDATAW.
type notifyIconData struct {
	size        uint32
	window      windows.HWND
	id          uint32
	flags       uint32
	callback    uint32
	icon        windows.Handle
	tip         [128]uint16
	state       uint32
	stateMask   uint32
	info        [256]uint16
	version     uint32
	infoTitle   [64]uint16
	infoFlags   uint32
	guid        windows.GUID
	balloonIcon windows.Handle
}

func text(value string) *uint16 {
	pointer, err := windows.UTF16PtrFromString(value)
	if err != nil {
		// Only a text with a zero byte fails, and none here holds one.
		return new(uint16)
	}

	return pointer
}

func showError(message string) {
	_, _ = windows.MessageBox(0, text(message), text(title),
		windows.MB_OK|windows.MB_ICONERROR|windows.MB_SETFOREGROUND)
}

func ask(question string) bool {
	const yes = 6

	answer, _ := windows.MessageBox(0, text(question), text(title),
		windows.MB_YESNO|windows.MB_ICONQUESTION|windows.MB_SETFOREGROUND)

	return answer == yes
}

func shellExecute(verb, file, arguments string, show int32) error {
	if err := windows.ShellExecute(0, text(verb), text(file), text(arguments), nil, show); err != nil {
		return fmt.Errorf("open %s: %w", file, err)
	}

	return nil
}

func post(window windows.HWND, id uint32) {
	_, _, _ = procPostMessage.Call(uintptr(window), uintptr(id), 0, 0)
}

func className(window windows.HWND) string {
	buffer := make([]uint16, textLimit)

	size, err := windows.GetClassName(window, &buffer[0], textLimit)
	if err != nil {
		return ""
	}

	return windows.UTF16ToString(buffer[:size])
}

func windowText(window windows.HWND) string {
	buffer := make([]uint16, textLimit)
	size, _, _ := procGetWindowText.Call(uintptr(window), uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))

	return windows.UTF16ToString(buffer[:size])
}

// collectWindow is made once: Windows callbacks are never freed.
var collectWindow = windows.NewCallback(func(window windows.HWND, list *[]windows.HWND) uintptr {
	*list = append(*list, window)

	return 1
})

func topLevelWindows() []windows.HWND {
	var out []windows.HWND

	// An error leaves the windows found so far, which is all a caller can use.
	_ = windows.EnumWindows(collectWindow, unsafe.Pointer(&out))

	return out
}

func bringForward(window windows.HWND) {
	if minimised, _, _ := procIsIconic.Call(uintptr(window)); minimised != 0 {
		_, _, _ = procShowWindow.Call(uintptr(window), swRestore)
	}

	_, _, _ = procSetForegroundWindow.Call(uintptr(window))
}

func loadIcon(file []byte) (windows.Handle, error) {
	size, _, _ := procGetSystemMetrics.Call(smSmallIconWide)

	image, err := pickImage(file, int(size))
	if err != nil {
		return 0, err
	}

	if len(image) == 0 {
		return 0, errNoIcon
	}

	icon, _, err := procCreateIconFromResourceEx.Call(uintptr(unsafe.Pointer(&image[0])), uintptr(len(image)),
		1, iconVersion, size, size, 0)
	if icon == 0 {
		return 0, fmt.Errorf("read the icon: %w", err)
	}

	return windows.Handle(icon), nil
}
