//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// appIdentity is the AppUserModelID of Prusa Connect: windows with the same one
// share a button on the taskbar. Edge and Chrome derive the identity of an app
// window from its address without the port, so every web app on localhost would
// share one button. The installer gives the shortcuts the same identity, which
// is how a pinned shortcut and the window become one button.
const appIdentity = "PrusaConnect.Window"

// iconFile is the icon the installer puts beside this program.
const iconFile = "prusa-connect.ico"

var (
	procGetWindowPropertyStore = shell32.NewProc("SHGetPropertyStoreForWindow")
	procSetProcessIdentity     = shell32.NewProc("SetCurrentProcessExplicitAppUserModelID")

	//nolint:mnd // Windows sets the numbers of this interface.
	propertyStoreID = windows.GUID{
		Data1: 0x886d8eeb, Data2: 0x8cf2, Data3: 0x4446,
		Data4: [8]byte{0x8d, 0x02, 0xcd, 0xba, 0x1d, 0xbd, 0xcf, 0x99},
	}
	//nolint:mnd // Windows sets the numbers of these properties.
	appUserModel = windows.GUID{
		Data1: 0x9f4c2855, Data2: 0x9f79, Data3: 0x4b39,
		Data4: [8]byte{0xa8, 0xd0, 0xe1, 0xd4, 0x2d, 0xe1, 0xd5, 0xf3},
	}
)

// The numbers of the System.AppUserModel properties.
const (
	relaunchCommand = 2
	relaunchIcon    = 3
	relaunchName    = 4
	identity        = 5
)

const variantText = 31 // VT_LPWSTR

type propertyKey struct {
	set    windows.GUID
	number uint32
}

// variant is a PROPVARIANT that holds a text or nothing.
type variant struct {
	kind uint16
	_    [3]uint16
	text *uint16
	_    uintptr
}

// propertyStore is the COM interface IPropertyStore.
type propertyStore struct {
	methods *struct {
		queryInterface, addRef, release            uintptr
		getCount, getAt, getValue, setValue, write uintptr
	}
}

func (s *propertyStore) release() {
	_, _, _ = syscall.SyscallN(s.methods.release, uintptr(unsafe.Pointer(s)))
}

func (s *propertyStore) set(number uint32, value string) error {
	key := propertyKey{set: appUserModel, number: number}
	held := variant{kind: variantText, text: text(value)}

	result, _, _ := syscall.SyscallN(s.methods.setValue, uintptr(unsafe.Pointer(s)),
		uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&held)))
	if failed(result) {
		return fmt.Errorf("set window property %d: %w", number, windows.Errno(result))
	}

	return nil
}

func (s *propertyStore) get(number uint32) string {
	key := propertyKey{set: appUserModel, number: number}

	var held variant

	result, _, _ := syscall.SyscallN(s.methods.getValue, uintptr(unsafe.Pointer(s)),
		uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&held)))
	if failed(result) || held.kind != variantText || held.text == nil {
		return ""
	}

	defer windows.CoTaskMemFree(unsafe.Pointer(held.text))

	return windows.UTF16PtrToString(held.text)
}

// failed reads an HRESULT, whose sign bit marks a failure.
func failed(result uintptr) bool { return result&0x80000000 != 0 }

func windowProperties(window windows.HWND) (*propertyStore, error) {
	var store *propertyStore

	result, _, _ := procGetWindowPropertyStore.Call(uintptr(window),
		uintptr(unsafe.Pointer(&propertyStoreID)), uintptr(unsafe.Pointer(&store)))
	if failed(result) || store == nil {
		return nil, fmt.Errorf("open the properties of the window: %w", windows.Errno(result))
	}

	return store, nil
}

func windowIdentity(window windows.HWND) string {
	store, err := windowProperties(window)
	if err != nil {
		return ""
	}
	defer store.release()

	return store.get(identity)
}

// setWindowIdentity gives the window its own button on the taskbar, and tells
// Windows what a pinned button starts. The identity comes last, because Windows
// reads the other properties when it is set.
func setWindowIdentity(window windows.HWND) error {
	program, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find this program: %w", err)
	}

	store, err := windowProperties(window)
	if err != nil {
		return err
	}
	defer store.release()

	if err = store.set(relaunchCommand, `"`+program+`"`); err != nil {
		return err
	}

	if err = store.set(relaunchName, title); err != nil {
		return err
	}

	icon := filepath.Join(filepath.Dir(program), iconFile)
	if _, err = os.Stat(icon); err == nil {
		if err = store.set(relaunchIcon, icon+",0"); err != nil {
			return err
		}
	}

	return store.set(identity, appIdentity)
}

// identifyProcess gives this program's own messages the same identity.
func identifyProcess() {
	_, _, _ = procSetProcessIdentity.Call(uintptr(unsafe.Pointer(text(appIdentity))))
}

// enterCOM prepares this thread for the property store, and returns the call
// that ends it. COM belongs to a thread, so the goroutine stays on one.
func enterCOM() func() {
	runtime.LockOSThread()

	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		// S_FALSE, a thread already prepared, comes back as an error too, and
		// it needs the same closing call.
		if errno, ok := err.(syscall.Errno); !ok || failed(uintptr(errno)) { //nolint:errorlint // never wrapped.
			return runtime.UnlockOSThread
		}
	}

	return func() {
		windows.CoUninitialize()
		runtime.UnlockOSThread()
	}
}
