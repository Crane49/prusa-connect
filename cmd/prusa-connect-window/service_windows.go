//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/prusa3d/prusa-connect/internal/kernel/winservice"
)

const (
	actionStart   = "start"
	actionStop    = "stop"
	actionRestart = "restart"

	// stopTimeout is a little longer than the service tells Windows a stop
	// may take.
	stopTimeout  = winservice.StopWaitHint + 5*time.Second
	stopInterval = 300 * time.Millisecond
)

type serverState int

const (
	// stateUnknown is before the first answer of Windows, and after a failed
	// one. Another question follows within seconds.
	stateUnknown serverState = iota
	stateMissing
	stateStopped
	stateStarting
	stateStopping
	stateRunning
)

// serverStatus is what the icon and its menu show. url is empty while the
// service runs and the server does not answer yet.
type serverStatus struct {
	state serverState
	url   string
}

func (s serverStatus) text() string {
	switch s.state {
	case stateUnknown:
		return "Looking for the server"
	case stateMissing:
		return "The server is not installed"
	case stateStopped:
		return "The server is stopped"
	case stateStopping:
		return "The server is stopping"
	case stateStarting:
		return "The server is starting"
	case stateRunning:
		if s.url == "" {
			return "The server is starting"
		}

		return "The server is running"
	}

	return ""
}

// readStatus asks the service control manager, then the server itself.
func readStatus(ctx context.Context) serverStatus {
	process, err := queryService()
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return serverStatus{state: stateMissing}
	}

	if err != nil {
		return serverStatus{state: stateUnknown}
	}

	switch process.CurrentState {
	case windows.SERVICE_STOPPED:
		return serverStatus{state: stateStopped}
	case windows.SERVICE_STOP_PENDING:
		return serverStatus{state: stateStopping}
	case windows.SERVICE_RUNNING:
		return serverStatus{state: stateRunning, url: runningAddress(ctx)}
	default:
		return serverStatus{state: stateStarting}
	}
}

// runningAddress is empty while the server does not answer.
func runningAddress(ctx context.Context) string {
	listeners, err := serviceListeners()
	if err != nil {
		return ""
	}

	address, err := findServer(ctx, probeClient(), listeners)
	if err != nil {
		return ""
	}

	return address
}

// queryService opens the service for reading only. The mgr package asks for
// every right, and Windows gives those to an administrator alone.
func queryService() (windows.SERVICE_STATUS_PROCESS, error) {
	var status windows.SERVICE_STATUS_PROCESS

	manager, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return status, fmt.Errorf("open the service control manager: %w", err)
	}

	defer func() { _ = windows.CloseServiceHandle(manager) }() // a read-only handle.

	name, err := windows.UTF16PtrFromString(winservice.Name)
	if err != nil {
		return status, fmt.Errorf("name the service: %w", err)
	}

	service, err := windows.OpenService(manager, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return status, fmt.Errorf("open the service: %w", err)
	}

	defer func() { _ = windows.CloseServiceHandle(service) }() // a read-only handle.

	size := uint32(unsafe.Sizeof(status))
	if err = windows.QueryServiceStatusEx(service, windows.SC_STATUS_PROCESS_INFO,
		(*byte)(unsafe.Pointer(&status)), size, &size); err != nil {
		return status, fmt.Errorf("read the state of the service: %w", err)
	}

	return status, nil
}

// askForService runs this program again as an administrator, because only an
// administrator may start or stop the service. Windows asks the person first,
// and a no comes back as ERROR_CANCELLED.
func askForService(action string) error {
	program, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find this program: %w", err)
	}

	return shellExecute("runas", program, "-service "+action, windows.SW_HIDE)
}

// runServiceAction is the part askForService runs as an administrator. The
// person sees a failure in a message, because this program has no console.
func runServiceAction(action string) error {
	err := controlService(action)
	if err != nil {
		showError("Windows could not " + action + " the Prusa Connect server.\n\n" + err.Error())
	}

	return err
}

func controlService(action string) error {
	manager, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("open the service control manager: %w", err)
	}

	defer func() { _ = manager.Disconnect() }() // the process ends next.

	service, err := manager.OpenService(winservice.Name)
	if err != nil {
		return fmt.Errorf("open the service: %w", err)
	}

	defer func() { _ = service.Close() }() // the process ends next.

	switch action {
	case actionStart:
		return startService(service)
	case actionStop:
		return stopService(service)
	case actionRestart:
		if err = stopService(service); err != nil {
			return err
		}

		return startService(service)
	default:
		return fmt.Errorf("unknown action %q", action) //nolint:err113 // read by a person, never compared.
	}
}

func startService(service *mgr.Service) error {
	err := service.Start()
	if err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
		return fmt.Errorf("start the service: %w", err)
	}

	return nil
}

func stopService(service *mgr.Service) error {
	status, err := service.Control(svc.Stop)
	if errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("stop the service: %w", err)
	}

	for deadline := time.Now().Add(stopTimeout); status.State != svc.Stopped; {
		if time.Now().After(deadline) {
			return errors.New("the server did not stop in time") //nolint:err113 // read by a person, never compared.
		}

		time.Sleep(stopInterval)

		if status, err = service.Query(); err != nil {
			return fmt.Errorf("read the state of the service: %w", err)
		}
	}

	return nil
}
