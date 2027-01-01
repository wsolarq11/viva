//go:build windows

package windows

import (
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	trashOperationClass     = guid{0x3ad05575, 0x8857, 0x4850, [8]byte{0x92, 0x77, 0x11, 0xb8, 0x5b, 0xdb, 0x8e, 0x09}}
	trashOperationInterface = guid{0x947aab5f, 0x0a5c, 0x4c13, [8]byte{0xb4, 0xd6, 0x4b, 0xf7, 0x83, 0x6f, 0xc9, 0xf8}}
)

const (
	trashOperationFlags  = 0x4 | 0x10 | 0x40 | 0x200 | 0x400 | 0x80000 | 0x20000000
	recycleIfPossible    = 0x80
	copyEngineNotHandled = 0x00270003
	trashAbort           = 0x80004004
)

// MoveToTrash recycles one item through IFileOperation. The sink refuses
// deletes without recycling and requires a resulting recycled item. Capacity
// is checked first because the Shell may flag an oversized file as recyclable
// but delete it permanently. Windows caches bin settings: unexpected permanent
// deletion is detected afterward and cannot be rolled back by any Shell API.
func MoveToTrash(path string) (result string, err error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if info.Mode().IsRegular() {
		capacity, err := recycleCapacity(path)
		if err != nil {
			return "", err
		}
		if uint64(info.Size()) > capacity {
			return "", fmt.Errorf("windows: item is larger than the Recycle Bin")
		}
	}
	err = withSTA(func() error {
		var moveErr error
		result, moveErr = recycleItem(path)
		return moveErr
	})
	return result, err
}

func recycleItem(path string) (string, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	itemInterface := guid{0x43826d1e, 0xe718, 0x42ee, [8]byte{0xbc, 0x55, 0xa1, 0xe2, 0x61, 0xc3, 0x7b, 0xfe}}
	var item, operation uintptr
	status, _, _ := shell.NewProc("SHCreateItemFromParsingName").Call(uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&itemInterface)), uintptr(unsafe.Pointer(&item)))
	if err := hresult(status); err != nil {
		return "", fmt.Errorf("windows: parse trash item: %w", err)
	}
	if item == 0 {
		return "", fmt.Errorf("windows: Shell returned no trash item")
	}
	defer release(&item)
	status, _, _ = createCOM.Call(uintptr(unsafe.Pointer(&trashOperationClass)), 0, classInProcess, uintptr(unsafe.Pointer(&trashOperationInterface)), uintptr(unsafe.Pointer(&operation)))
	if err := hresult(status); err != nil {
		return "", err
	}
	if operation == 0 {
		return "", fmt.Errorf("windows: Shell returned no file operation")
	}
	sink := newRecycleSink()
	defer sink.close()
	defer release(&operation)
	if err := hresult(comCall1(operation, 5, trashOperationFlags)); err != nil {
		return "", err
	}
	if err := hresult(comCall2(operation, 18, item, uintptr(unsafe.Pointer(sink)))); err != nil {
		return "", err
	}
	status = comCall0(operation, 21)
	var aborted int32
	abortStatus := comCall1(operation, 22, uintptr(unsafe.Pointer(&aborted)))
	runtime.KeepAlive(sink)
	if err := sink.outcome(status, abortStatus, aborted != 0); err != nil {
		return "", err
	}
	return sink.result, nil
}
