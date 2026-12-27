//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	trayClass = "PrusaConnectTray"
	mutexName = `Local\PrusaConnectTray`
	// trayIconID names the icon among the icons of this window.
	trayIconID = 1

	messageIcon   = wmApp + 1
	messageOpen   = wmApp + 2
	messageStatus = wmApp + 3
	// messageRefused reports that the person said no to the administrator
	// prompt, or that it could not be shown.
	messageRefused = wmApp + 4

	statusInterval = 5 * time.Second
	// findAttempts and findInterval bound the wait for the window of an icon
	// that started a moment ago.
	findAttempts = 20
	findInterval = 100 * time.Millisecond

	wordBits = 16
	lowWord  = 1<<wordBits - 1
)

const (
	itemOpen = iota + 1
	itemBrowser
	itemStart
	itemStop
	itemRestart
	itemStartup
	itemQuit
)

// tray is the icon and the hidden window that gets its messages. Every field
// but status and app belongs to the thread that runs the message loop.
type tray struct {
	window         windows.HWND
	running        windows.Handle
	stopped        windows.Handle
	taskbarCreated uint32
	// openWhenReady is set by a request to open that came before the server
	// answered.
	openWhenReady bool
	// startAsked is set once the person agreed to start the server. It reads
	// as stopped for a moment longer, and that is no reason to ask again.
	startAsked bool
	// asking is set while a question is open. The icon still gets clicks then.
	asking bool

	app appWindow

	refresh chan struct{}

	mu     sync.Mutex
	status serverStatus
}

// showTray shows the icon until the person closes it. One icon runs for each
// person who is signed in: a second start opens the window of the first.
func showTray(open bool) error {
	name, err := windows.UTF16PtrFromString(mutexName)
	if err != nil {
		return fmt.Errorf("name the lock: %w", err)
	}

	// The handle is never closed: Windows frees the mutex when the process ends.
	if _, err = windows.CreateMutex(nil, false, name); errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		if open {
			askRunningTray()
		}

		return nil
	}

	// Windows delivers the messages of a window to the thread that made it.
	runtime.LockOSThread()

	if err = runTray(open); err != nil {
		showError("The Prusa Connect icon could not start.\n\n" + err.Error())
	}

	return err
}

// askRunningTray tells the icon that already runs to open the window.
func askRunningTray() {
	for range findAttempts {
		window, _, _ := procFindWindow.Call(uintptr(unsafe.Pointer(text(trayClass))), 0)
		if window != 0 {
			_, _, _ = procAllowSetForegroundWindow.Call(anyProcess)
			post(windows.HWND(window), messageOpen)

			return
		}

		time.Sleep(findInterval)
	}
}

func runTray(open bool) error {
	// Without this, Windows scales the icon and blurs it.
	_, _, _ = procSetProcessDPIAware.Call()

	identifyProcess()

	icon := &tray{openWhenReady: open, refresh: make(chan struct{}, 1)}

	var err error
	if icon.running, err = loadIcon(runningIcon); err != nil {
		return err
	}

	if icon.stopped, err = loadIcon(stoppedIcon); err != nil {
		return err
	}

	created, _, _ := procRegisterWindowMessage.Call(uintptr(unsafe.Pointer(text("TaskbarCreated"))))
	icon.taskbarCreated = uint32(created) //nolint:gosec // a message id is 32 bits wide.

	if err = icon.createWindow(); err != nil {
		return err
	}

	icon.add()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go icon.watch(ctx)

	var next message

	for {
		// 0 is the quit message, and -1 a failure this loop cannot go on from.
		result, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&next)), 0, 0, 0)
		if int32(result) <= 0 { //nolint:gosec // the result is a BOOL, 32 bits wide.
			return nil
		}

		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&next)))
		_, _, _ = procDispatchMessage.Call(uintptr(unsafe.Pointer(&next)))
	}
}

// createWindow makes a window that is never shown. It is an ordinary window
// and not a message-only one, because the installer closes this program by
// sending WM_CLOSE to its windows, and Windows lists no message-only window.
func (t *tray) createWindow() error {
	var instance windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &instance); err != nil {
		return fmt.Errorf("find this program: %w", err)
	}

	class := windowClass{
		procedure: windows.NewCallback(t.handle),
		instance:  instance,
		className: text(trayClass),
	}
	class.size = uint32(unsafe.Sizeof(class))

	if atom, _, err := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&class))); atom == 0 {
		return fmt.Errorf("register the window class: %w", err)
	}

	window, _, err := procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(class.className)),
		uintptr(unsafe.Pointer(text(title))), 0, 0, 0, 0, 0, 0, 0, uintptr(instance), 0)
	if window == 0 {
		return fmt.Errorf("create the window: %w", err)
	}

	t.window = windows.HWND(window)

	return nil
}

func (t *tray) handle(window windows.HWND, id uint32, wParam, lParam uintptr) uintptr {
	switch id {
	case messageIcon:
		t.iconEvent(lParam&lowWord, wParam)
	case messageOpen:
		t.open()
	case messageStatus:
		t.update(nimModify)

		t.openIfReady()
	case messageRefused:
		t.openWhenReady, t.startAsked = false, false
	case t.taskbarCreated:
		// Explorer started again, with an empty notification area.
		t.add()
	case wmQueryEnd:
		return 1
	case wmEndSession:
		if wParam != 0 {
			_, _, _ = procDestroyWindow.Call(uintptr(window))
		}
	case wmClose:
		_, _, _ = procDestroyWindow.Call(uintptr(window))
	case wmDestroy:
		t.update(nimDelete)
		_, _, _ = procPostQuitMessage.Call(0)
	default:
		result, _, _ := procDefWindowProc.Call(uintptr(window), uintptr(id), wParam, lParam)

		return result
	}

	return 0
}

func (t *tray) iconEvent(event, position uintptr) {
	switch event {
	case ninSelect, ninKeySelect:
		t.open()
	case wmContextMenu:
		// The low and high words are signed: a screen may lie left of or
		// above the main one.
		t.menu(signedWord(position), signedWord(position>>wordBits))
	}
}

// signedWord reads the low 16 bits as a signed number.
func signedWord(value uintptr) uintptr {
	return uintptr(int16(value & lowWord)) //nolint:gosec // the sign is what is read here.
}

// open shows the web app. When the server does not answer yet, the window
// opens as soon as it does.
func (t *tray) open() {
	status := t.current()
	t.openWhenReady, t.startAsked = false, false

	if status.url != "" {
		go func() {
			if err := t.app.open(status.url); err != nil {
				showError("The Prusa Connect window could not open.\n\n" + err.Error())
			}
		}()

		return
	}

	switch status.state {
	case stateMissing:
		go showError("The Prusa Connect server is not installed on this computer.")
	case stateStopped, stateStopping:
		if t.confirm("The Prusa Connect server is stopped. Start it?") {
			t.openWhenReady, t.startAsked = true, true
			t.control(actionStart)
		}
	case stateUnknown, stateStarting, stateRunning:
		t.openWhenReady = true
	}
}

// openIfReady answers a request to open that came before the state was known.
func (t *tray) openIfReady() {
	status := t.current()
	notThere := status.state == stateMissing || status.state == stateStopped

	if t.openWhenReady && (status.url != "" || (notThere && !t.startAsked)) {
		t.open()
	}
}

func (t *tray) confirm(question string) bool {
	if t.asking {
		return false
	}

	t.asking = true
	defer func() { t.asking = false }()

	return ask(question)
}

func (t *tray) control(action string) {
	go func() {
		err := askForService(action)
		if err != nil {
			post(t.window, messageRefused)
		}

		if err != nil && !errors.Is(err, windows.ERROR_CANCELLED) {
			showError("Windows could not " + action + " the Prusa Connect server.\n\n" + err.Error())
		}

		select {
		case t.refresh <- struct{}{}:
		default:
		}
	}()
}

func (t *tray) menu(x, y uintptr) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}

	defer func() { _, _, _ = procDestroyMenu.Call(menu) }()

	status := t.current()

	insert := func(id int, label string, flags uintptr) {
		_, _, _ = procAppendMenu.Call(menu, flags, uintptr(id), uintptr(unsafe.Pointer(text(label))))
	}
	add := func(id int, label string, enabled bool) {
		if enabled {
			insert(id, label, 0)
		} else {
			insert(id, label, mfGrayed)
		}
	}
	separate := func() { _, _, _ = procAppendMenu.Call(menu, mfSeparator, 0, 0) }

	add(itemOpen, "Open Prusa Connect", status.state != stateMissing)
	add(itemBrowser, "Open in the browser", status.url != "")
	separate()
	add(0, status.text(), false)
	add(itemStart, "Start the server", status.state == stateStopped)
	add(itemStop, "Stop the server", status.state == stateRunning)
	add(itemRestart, "Restart the server", status.state == stateRunning)
	separate()

	if startsWithWindows() {
		insert(itemStartup, "Start with Windows", mfChecked)
	} else {
		insert(itemStartup, "Start with Windows", 0)
	}

	add(itemQuit, "Close this icon (the server keeps running)", true)

	_, _, _ = procSetMenuDefaultItem.Call(menu, itemOpen, 0)

	// Without the foreground, a click outside the menu does not close it.
	_, _, _ = procSetForegroundWindow.Call(uintptr(t.window))
	chosen, _, _ := procTrackPopupMenuEx.Call(menu, tpmReturnCmd|tpmRightButton, x, y, uintptr(t.window), 0)

	t.choose(int(chosen), status)
}

func (t *tray) choose(item int, status serverStatus) {
	switch item {
	case itemOpen:
		t.open()
	case itemBrowser:
		if err := openInBrowser(status.url); err != nil {
			showError("The browser could not open.\n\n" + err.Error())
		}
	case itemStart:
		t.control(actionStart)
	case itemStop:
		if t.confirm("Stop the Prusa Connect server?\n\n" +
			"Printers go on printing, but nobody can see or control them here until it starts again.") {
			t.control(actionStop)
		}
	case itemRestart:
		t.control(actionRestart)
	case itemStartup:
		if err := setStartsWithWindows(!startsWithWindows()); err != nil {
			showError("The choice could not be saved.\n\n" + err.Error())
		}
	case itemQuit:
		post(t.window, wmClose)
	}
}

func (t *tray) current() serverStatus {
	t.mu.Lock()
	defer t.mu.Unlock()

	return t.status
}

// watch reads the state of the server until the program ends. The questions
// can take seconds, so they are asked away from the message loop.
func (t *tray) watch(ctx context.Context) {
	ticker := time.NewTicker(statusInterval)
	defer ticker.Stop()

	for {
		status := readStatus(ctx)

		t.mu.Lock()
		t.status = status
		t.mu.Unlock()

		post(t.window, messageStatus)
		t.app.keepIdentity()

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-t.refresh:
		}
	}
}

func (t *tray) add() {
	t.update(nimAdd)
	t.update(nimSetVersion)
}

func (t *tray) update(action uintptr) {
	status := t.current()

	data := notifyIconData{
		window:   t.window,
		id:       trayIconID,
		flags:    nifMessage | nifIcon | nifTip | nifShowTip,
		callback: messageIcon,
		icon:     t.stopped,
		version:  notifyVersion,
	}
	data.size = uint32(unsafe.Sizeof(data))

	if status.url != "" {
		data.icon = t.running
	}

	copy(data.tip[:len(data.tip)-1], windows.StringToUTF16(title+"\n"+status.text()))

	// At sign-in this can run before the taskbar exists. Windows then sends
	// TaskbarCreated, which adds the icon.
	added, _, _ := procShellNotifyIcon.Call(action, uintptr(unsafe.Pointer(&data)))

	// A lost icon is added again at the next reading.
	if added == 0 && action == nimModify {
		t.add()
	}
}
