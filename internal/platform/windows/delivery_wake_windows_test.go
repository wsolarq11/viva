//go:build windows

package windows

import (
	"errors"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/vivaui/viva/internal/platform"
)

// This creates only a message-only HWND: no GUI, desktop window or renderer.
func TestDeliveryWakeSurvivesPostedQueueQuotaWithoutAnotherPost(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	application := &windowsApplication{}
	if err := application.openWakeWindow(); err != nil {
		t.Fatal(err)
	}
	defer application.closeWakeWindow()
	window := application.wakeWindow.Load()
	filled := false
	for range 100000 {
		if ok, _, _ := postMessage.Call(window, wmNull, 0, 0); ok == 0 {
			filled = true
			break
		}
	}
	if !filled {
		t.Fatal("did not reach native posted queue quota")
	}
	var ran atomic.Bool
	result := make(chan error, 1)
	go func() { result <- application.PostChecked(func() { ran.Store(true) }) }()
	if !modalPump(3*time.Second, ran.Load) {
		t.Fatal("sole sent wake lost to posted queue quota/modal loop")
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	// Empty this thread's posted queue before the next test reuses the thread.
	modalPump(20*time.Millisecond, func() bool { return false })
}

func TestDeliveryWakeRejectsAClosedLoop(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	application := &windowsApplication{}
	if err := application.openWakeWindow(); err != nil {
		t.Fatal(err)
	}
	application.closeWakeWindow()
	if err := application.PostChecked(func() { t.Error("closed loop ran work") }); err == nil {
		t.Fatal("closed loop accepted work")
	}
}

func TestDeliveryFinalQuitSurvivesPostedQuotaAndModalLoop(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	application := &windowsApplication{}
	if err := application.openWakeWindow(); err != nil {
		t.Fatal(err)
	}
	defer application.closeWakeWindow()
	name, instance, unregister := registerSessionTestClass(t, "VivaDeliveryQuitMessageOnlyTest")
	defer unregister()
	var closed atomic.Bool
	state := &windowState{application: application, config: platform.Config{OnClosed: func() { closed.Store(true) }}}
	pending.Store(state)
	hwnd, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(name)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, instance, 0)
	pending.Store(nil)
	if hwnd == 0 {
		t.Fatal(err)
	}
	application.windows++
	defer func() {
		if ok, _, _ := isWindow.Call(hwnd); ok != 0 {
			destroyWindow.Call(hwnd)
		}
	}()
	filled := false
	for range 100000 {
		if ok, _, _ := postMessage.Call(application.wakeWindow.Load(), wmNull, 0, 0); ok == 0 {
			filled = true
			break
		}
	}
	if !filled {
		t.Fatal("native posted quota was not reached")
	}
	go application.Quit()
	if !modalPump(3*time.Second, closed.Load) {
		t.Fatal("final Quit lost to native quota/modal loop")
	}
	modalPump(20*time.Millisecond, func() bool { return false })
}

func TestDeliveryWakeFailureTerminatesLiveLoopThroughNativeOwner(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	application := &windowsApplication{}
	if err := application.openWakeWindow(); err != nil {
		t.Fatal(err)
	}
	defer application.closeWakeWindow()
	name, instance, unregister := registerSessionTestClass(t, "VivaDeliveryFaultMessageOnlyTest")
	defer unregister()
	var closed atomic.Bool
	state := &windowState{application: application, config: platform.Config{OnClosed: func() { closed.Store(true) }}}
	pending.Store(state)
	hwnd, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(name)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, instance, 0)
	pending.Store(nil)
	if hwnd == 0 {
		t.Fatal(err)
	}
	application.windows++
	defer func() {
		if live, _, _ := isWindow.Call(hwnd); live != 0 {
			destroyWindow.Call(hwnd)
		}
	}()
	fault := errors.New("injected native wake failure")
	application.sendWake = func(uintptr, uintptr) error { return fault }
	result := make(chan error, 1)
	go func() { result <- application.PostChecked(func() { t.Error("failed delivery ran callback") }) }()
	if !modalPump(time.Second, closed.Load) {
		t.Fatal("wake failed while native loop remained alive and refused closing")
	}
	if err := <-result; !errors.Is(err, fault) || !errors.Is(application.firstErr, fault) {
		t.Fatalf("native owner lost failure: post=%v loop=%v", err, application.firstErr)
	}
}

func TestDeliveryOldFaultCannotTerminateAnotherNativeOwner(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	application := &windowsApplication{}
	if err := application.openWakeWindow(); err != nil {
		t.Fatal(err)
	}
	defer application.closeWakeWindow()
	application.postErr = errors.New("old fault")
	if accepted := wakeProc(application.wakeWindow.Load(), wmDeliveryFault, application.wakeID+1, 0); accepted != 0 || application.firstErr != nil {
		t.Fatalf("wrong owner accepted fault: %d %v", accepted, application.firstErr)
	}
}
