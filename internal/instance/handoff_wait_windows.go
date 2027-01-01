//go:build windows

package instance

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

type nativeHandoffRelease struct{ handle windows.Handle }

const handoffSupported = true

func handoffEventName(token string) (*uint16, error) {
	return windows.UTF16PtrFromString(`Localiva-handoff-release-` + token)
}

func newHandoffRelease(token string) (handoffRelease, error) {
	name, err := handoffEventName(token)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateEvent(nil, 1, 0, name)
	if err != nil {
		if h != 0 {
			windows.CloseHandle(h)
		}
		return nil, err
	}
	return &nativeHandoffRelease{handle: h}, nil
}

func (n *nativeHandoffRelease) Signal() error { return windows.SetEvent(n.handle) }
func (n *nativeHandoffRelease) Close() error  { return windows.CloseHandle(n.handle) }

type nativeHandoffWait struct {
	mu                sync.Mutex
	process, released windows.Handle
}

func bindHandoffWait(conn net.Conn, token string) (handoffWait, error) {
	pid, err := verifyPipeServer(conn)
	if err != nil {
		return nil, err
	}
	// Open now, while the authenticated server connection is alive. Waiting
	// never reopens this PID and therefore cannot follow a reused process ID.
	process, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return nil, err
	}
	name, err := handoffEventName(token)
	if err != nil {
		windows.CloseHandle(process)
		return nil, err
	}
	released, err := windows.OpenEvent(windows.SYNCHRONIZE, false, name)
	if err != nil {
		windows.CloseHandle(process)
		return nil, err
	}
	return &nativeHandoffWait{process: process, released: released}, nil
}

func (n *nativeHandoffWait) Wait(ctx context.Context, deadline time.Time) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.process == 0 {
		return ErrHandoffCanceled
	}
	_, err := waitNativeContext(ctx, []windows.Handle{n.released, n.process}, deadline)
	return err
}

func (n *nativeHandoffWait) Close() error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.process == 0 {
		return nil
	}
	err := errors.Join(windows.CloseHandle(n.process), windows.CloseHandle(n.released))
	n.process, n.released = 0, 0
	return err
}

// waitNativeContext waits in the kernel for release/process exit or cancellation.
// The cancellation callback is joined before its event handle is closed.
func waitNativeContext(ctx context.Context, handles []windows.Handle, deadline time.Time) (index uint32, failure error) {
	index = ^uint32(0)
	if err := ctx.Err(); err != nil {
		return index, err
	}
	if caller, ok := ctx.Deadline(); ok {
		deadline = minTime(deadline, caller)
	}
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return index, context.DeadlineExceeded
	}
	canceled, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return index, err
	}
	defer windows.CloseHandle(canceled)
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { windows.SetEvent(canceled); close(done) })
	defer func() {
		if !stop() {
			<-done
		}
	}()
	all := append(append([]windows.Handle(nil), handles...), canceled)
	ms := uint32(min((remaining+time.Millisecond-1)/time.Millisecond, time.Duration(windows.INFINITE-1)))
	result, err := windows.WaitForMultipleObjects(all, false, ms)
	if err != nil {
		return index, err
	}
	if result < windows.WAIT_OBJECT_0+uint32(len(handles)) {
		index = result - windows.WAIT_OBJECT_0
	}
	if result >= windows.WAIT_ABANDONED && result < windows.WAIT_ABANDONED+uint32(len(handles)) {
		index = result - windows.WAIT_ABANDONED
	}
	if err := ctx.Err(); err != nil {
		return index, err
	}
	if !time.Now().Before(deadline) || result == uint32(windows.WAIT_TIMEOUT) {
		return index, context.DeadlineExceeded
	}
	if result >= windows.WAIT_OBJECT_0 && result < windows.WAIT_OBJECT_0+uint32(len(handles)) {
		return result - windows.WAIT_OBJECT_0, nil
	}
	if result >= windows.WAIT_ABANDONED && result < windows.WAIT_ABANDONED+uint32(len(handles)) {
		return result - windows.WAIT_ABANDONED, nil
	}
	return index, fmt.Errorf("instance: native wait returned %d", result)
}
