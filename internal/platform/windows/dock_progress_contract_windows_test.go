//go:build windows

package windows

import (
	"reflect"
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

func TestNativeTaskbarProgressStateTransitions(t *testing.T) {
	var states []uintptr
	var values [][2]uintptr
	var vtable [11]uintptr
	vtable[taskbarSetProgressState] = syscall.NewCallback(func(_ uintptr, hwnd, state uintptr) uintptr { states = append(states, state); return 0 })
	vtable[taskbarSetProgressValue] = syscall.NewCallback(func(_ uintptr, hwnd, done, total uintptr) uintptr {
		values = append(values, [2]uintptr{done, total})
		return 0
	})
	object := &struct{ vtable *[11]uintptr }{&vtable}
	application := &windowsApplication{taskbar: uintptr(unsafe.Pointer(object))}
	window := &windowState{application: application, window: 123}
	windowStates.Store(uintptr(123), window)
	defer windowStates.Delete(uintptr(123))
	application.SetProgress(-1)
	if err := application.SetProgressIndeterminate(); err != nil {
		t.Fatal(err)
	}
	application.SetProgress(0)
	application.SetProgress(.5)
	application.SetProgress(-1)
	if !reflect.DeepEqual(states, []uintptr{0, 1, 2, 2, 0}) || !reflect.DeepEqual(values, [][2]uintptr{{0, 10000}, {5000, 10000}}) {
		t.Fatalf("states=%v values=%v", states, values)
	}
	runtime.KeepAlive(object)
}
