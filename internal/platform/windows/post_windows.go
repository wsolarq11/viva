//go:build windows

package windows

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// Posted work is woken through a message-only window, not a thread message.
// A modal Win32 loop — a native menu, a dialog — retrieves messages and hands
// each one to DispatchMessage, but a thread message has no window to reach, so
// the modal loop consumes it and the event loop never sees the wake. The
// coalescing flag then stayed set and every later Post was accepted and never
// run: work waiting on the loop hung until restart while requests that never
// need the loop, such as a protocol handshake or a catalog listing, kept
// answering. A window message is dispatched to its window procedure even
// inside a modal loop, so the work runs there instead.
const (
	// hwndMessage is HWND_MESSAGE: the window is message-only and has no
	// presence on any desktop.
	hwndMessage = ^uintptr(2)
	// wakeClassName names the message-only window Post wakes.
	wakeClassName   = "VivaNativeWake"
	wmDeliveryFault = 0x805b
)

var (
	sendNotifyMessage = user.NewProc("SendNotifyMessageW")
	wakeClassOnce     sync.Once
	wakeClassNamePtr  *uint16
	wakeClassErr      error
	wakeCallbackOnce  sync.Once
	wakeCallback      uintptr
	// wakeOwner is the application whose loop drains the posted work. There is
	// one native application per process.
	wakeOwner    atomic.Pointer[windowsApplication]
	wakeIdentity atomic.Uintptr
)

// wakeProc runs posted work for the wake window. A modal loop dispatches the
// wake here just as the application's own loop does.
func wakeProc(window, kind, first, second uintptr) (result uintptr) {
	if kind == wmDeliveryFault {
		if application := wakeOwner.Load(); application != nil && application.wakeID == first && application.wakeWindow.Load() == window {
			application.endDeliveryLoop()
			return 1
		}
		return 0
	}
	if kind == wmQuitApplication {
		if application := wakeOwner.Load(); application != nil {
			application.closeAll()
		}
		return 0
	}
	if kind == wmNotificationActivation {
		activateSystemNotification(window, uint32(first), uint32(second))
		return 0
	}
	if kind == wmPost {
		if application := wakeOwner.Load(); application != nil {
			application.drainPosts()
		}
		return 0
	}
	result, _, _ = defaultWindowProc.Call(window, kind, first, second)
	return
}

// ensureWakeClass registers the wake window class once per process. A class
// registered here lives as long as the process; only the window is per loop.
func ensureWakeClass(instance uintptr) error {
	wakeClassOnce.Do(func() {
		wakeCallbackOnce.Do(func() { wakeCallback = syscall.NewCallback(wakeProc) })
		wakeClassNamePtr, _ = syscall.UTF16PtrFromString(wakeClassName)
		class := windowClass{
			Size:      uint32(unsafe.Sizeof(windowClass{})),
			Procedure: wakeCallback,
			Instance:  instance,
			Name:      wakeClassNamePtr,
		}
		if registered, _, err := registerClass.Call(uintptr(unsafe.Pointer(&class))); registered == 0 {
			wakeClassErr = fmt.Errorf("windows: register the wake class: %w", err)
		}
	})
	return wakeClassErr
}

// openWakeWindow creates the message-only window Post wakes. It must run on
// the event-loop thread.
func (application *windowsApplication) openWakeWindow() error {
	instance, _, _ := getModule.Call(0)
	if err := ensureWakeClass(instance); err != nil {
		return err
	}
	window, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(wakeClassNamePtr)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, instance, 0)
	if window == 0 {
		return fmt.Errorf("windows: create the wake window: %w", err)
	}
	application.wakeID = wakeIdentity.Add(1)
	application.wakeWindow.Store(window)
	wakeOwner.Store(application)
	return nil
}

// closeWakeWindow drops the wake window; no posted work runs after it.
func (application *windowsApplication) closeWakeWindow() {
	if window := application.wakeWindow.Swap(0); window != 0 {
		removeInteractiveNotifications(window)
		destroyWindow.Call(window)
	}
	application.postMu.Lock()
	clear(application.posts)
	application.posts = nil
	application.postMu.Unlock()
	wakeOwner.CompareAndSwap(application, nil)
}

// Post runs fn on the event-loop thread; it is safe from any goroutine.
func (application *windowsApplication) Post(fn func()) {
	if fn == nil {
		return
	}
	application.postMu.Lock()
	if application.postErr != nil {
		application.postMu.Unlock()
		return
	}
	application.posts = append(application.posts, fn)
	application.postMu.Unlock()
	if application.postWake.CompareAndSwap(false, true) && !application.wake() {
		// No wake reached the loop. Clear the flag so the next Post posts one
		// instead of leaving the work queued forever.
		application.postWake.Store(false)
	}
}

// PostChecked uses an asynchronous sent window message. Sent messages are
// dispatched by GetMessage/PeekMessage even inside modal loops and do not use
// the bounded posted-message quota. No application pointer crosses Win32.
// A failed send terminates the native loop through its owner and is returned
// to Delivery, which terminates outstanding rights.
func (application *windowsApplication) PostChecked(fn func()) error {
	if fn == nil {
		return nil
	}
	application.postMu.Lock()
	if application.postErr != nil {
		err := application.postErr
		application.postMu.Unlock()
		return err
	}
	window := application.wakeWindow.Load()
	if window == 0 {
		application.postMu.Unlock()
		return fmt.Errorf("windows: delivery loop has ended")
	}
	application.posts = append(application.posts, fn)
	application.postMu.Unlock()
	// Do not hold postMu: a send to this thread dispatches synchronously.
	if err := application.notifyWake(window, wmPost); err != nil {
		return application.failDelivery(window, err)
	}
	return nil
}

// failDelivery retires queued work and synchronously asks its sole native owner
// to terminate. This control message never retries a delivery or drains work.
// No Go lock crosses SendMessage: the owner can be inside a modal loop or
// already returning from its loop. Only that owner destroys this HWND, after
// the loop ends; a numeric identity prevents an old fault reaching a reused HWND.
func (application *windowsApplication) failDelivery(window uintptr, failure error) error {
	application.postMu.Lock()
	first := application.postErr == nil
	if first {
		application.postErr = failure
	}
	err := application.postErr
	clear(application.posts)
	application.posts = nil
	application.postMu.Unlock()
	if first {
		sendMessage.Call(window, wmDeliveryFault, application.wakeID, 0)
	}
	return err
}

// endDeliveryLoop runs only in the native owner's window procedure.
func (application *windowsApplication) endDeliveryLoop() {
	application.postMu.Lock()
	err := application.postErr
	application.postMu.Unlock()
	application.firstErr = errors.Join(application.firstErr, err)
	application.closeAll()
}

func (application *windowsApplication) notifyWake(window, kind uintptr) error {
	if application.sendWake != nil {
		return application.sendWake(window, kind)
	}
	if sent, _, err := sendNotifyMessage.Call(window, kind, 0, 0); sent == 0 {
		return fmt.Errorf("windows: send delivery wake: %w", err)
	}
	return nil
}

// wake asks the loop to drain the work Post accepted. The window message is
// the reliable form: a modal loop dispatches it to wakeProc. The thread
// message is only a fallback for a Post before the window exists.
func (application *windowsApplication) wake() bool {
	if window := application.wakeWindow.Load(); window != 0 {
		posted, _, _ := postMessage.Call(window, wmPost, 0, 0)
		return posted != 0
	}
	posted, _, _ := postThreadMessage.Call(uintptr(application.thread), wmPost, 0, 0)
	return posted != 0
}

// drainPosts runs the functions accepted since the last drain, in order. A
// function that posts another is picked up by this same drain.
func (application *windowsApplication) drainPosts() {
	application.postWake.Store(false)
	for {
		application.postMu.Lock()
		if len(application.posts) == 0 {
			application.postMu.Unlock()
			return
		}
		fn := application.posts[0]
		application.posts[0] = nil
		application.posts = application.posts[1:]
		application.postMu.Unlock()
		fn()
	}
}
