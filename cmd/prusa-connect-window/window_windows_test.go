//go:build windows

package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	helperVariable = "PRUSA_CONNECT_TEST_WINDOW"
	helperTitle    = "Prusa Connect test window"
)

// TestMain runs this test program as another program with a window, when the
// test of a foreign window starts it so.
func TestMain(m *testing.M) {
	if os.Getenv(helperVariable) == "" {
		os.Exit(m.Run())
	}

	runtime.LockOSThread()

	_, _, _ = procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(text("STATIC"))),
		uintptr(unsafe.Pointer(text(helperTitle))), 0, 0, 0, 0, 0, 0, 0, 0, 0)

	var next message
	for {
		if result, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&next)), 0, 0, 0); int32(result) <= 0 {
			return
		}

		_, _, _ = procDispatchMessage.Call(uintptr(unsafe.Pointer(&next)))
	}
}

func eventually(t *testing.T, what string, condition func() bool) {
	t.Helper()

	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if condition() {
			return
		}
	}

	t.Fatalf("timed out: %s", what)
}

// The browser owns the window, so the identity has to reach a window of
// another process.
func TestAWindowOfAnotherProgramGetsTheIdentity(t *testing.T) {
	defer enterCOM()()

	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	other := exec.CommandContext(t.Context(), program)
	other.Env = append(os.Environ(), helperVariable+"=1")

	if err = other.Start(); err != nil {
		t.Fatal(err)
	}

	defer func() { _ = other.Wait() }() // killed below, so it reports a failure.
	defer func() { _ = other.Process.Kill() }()

	var window windows.HWND

	eventually(t, "the other program shows no window", func() bool {
		for _, handle := range topLevelWindows() {
			if windowText(handle) == helperTitle {
				window = handle
			}
		}

		return window != 0
	})

	if err = setWindowIdentity(window); err != nil {
		t.Fatal(err)
	}

	if got := windowIdentity(window); got != appIdentity {
		t.Errorf("the window has the identity %q, want %q", got, appIdentity)
	}
}

func TestTheAppOpensOnceInAWindowWithItsOwnIdentity(t *testing.T) {
	if appBrowser() == "" {
		// The runner has both browsers, and a skip there would hide a lost check.
		if os.Getenv("CI") != "" {
			t.Fatal("neither Edge nor Chrome was found on the CI runner")
		}

		t.Skip("neither Edge nor Chrome is installed")
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<title>Prusa Connect</title>")) // a failed write leaves no window to find.
	}))
	defer server.Close()

	var app appWindow
	if err := app.open(server.URL + "/"); err != nil {
		t.Fatal(err)
	}

	if app.handle == 0 {
		t.Fatal("the browser opened no window for the app")
	}
	defer post(app.handle, wmClose)

	defer enterCOM()()

	if got := windowIdentity(app.handle); got != appIdentity {
		t.Errorf("the window has the identity %q, want %q", got, appIdentity)
	}

	// A program that started again finds the window by its identity.
	var restarted appWindow
	if err := restarted.open(server.URL + "/"); err != nil {
		t.Fatal(err)
	}

	if restarted.handle != app.handle {
		t.Error("a second request opened a second window")
	}
}

func TestTheChoiceToStartWithWindowsIsKept(t *testing.T) {
	for _, want := range []bool{false, true} {
		if err := setStartsWithWindows(want); err != nil {
			t.Fatal(err)
		}

		if got := startsWithWindows(); got != want {
			t.Errorf("starts with Windows: %t, want %t", got, want)
		}
	}
}
