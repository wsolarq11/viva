//go:build windows

package windows

import (
	"fmt"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

var (
	recycleSinkInterface = guid{0x04b0f1a7, 0x9490, 0x44bc, [8]byte{0x96, 0xe1, 0x42, 0x96, 0xa3, 0x12, 0x52, 0xe2}}
	recycleTable         [19]uintptr
	recycleTableOnce     sync.Once
	recycleSinks         sync.Map
)

type recycleSink struct {
	table              *[19]uintptr
	refs               atomic.Int32
	refused, permanent bool
	result             string
}

func newRecycleSink() *recycleSink {
	recycleTableOnce.Do(initRecycleTable)
	sink := &recycleSink{table: &recycleTable}
	sink.refs.Store(1)
	recycleSinks.Store(uintptr(unsafe.Pointer(sink)), sink)
	return sink
}

func (sink *recycleSink) close() { recycleSinks.Delete(uintptr(unsafe.Pointer(sink))) }
func recycleSinkAt(p uintptr) *recycleSink {
	value, _ := recycleSinks.Load(p)
	return value.(*recycleSink)
}

func initRecycleTable() {
	cb := syscall.NewCallback
	ok1 := cb(func(uintptr) uintptr { return 0 })
	ok2 := cb(func(uintptr, uintptr) uintptr { return 0 })
	ok3 := cb(func(uintptr, uintptr, uintptr) uintptr { return 0 })
	ok4 := cb(func(uintptr, uintptr, uintptr, uintptr) uintptr { return 0 })
	ok5 := cb(func(uintptr, uintptr, uintptr, uintptr, uintptr) uintptr { return 0 })
	ok6 := cb(func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr) uintptr { return 0 })
	ok7 := cb(func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uintptr) uintptr { return 0 })
	recycleTable = [19]uintptr{
		cb(func(this, requested, output uintptr) uintptr {
			*(*uintptr)(pointer(output)) = 0
			if id := *(*guid)(pointer(requested)); id != iidIUnknown && id != recycleSinkInterface {
				return 0x80004002
			}
			*(*uintptr)(pointer(output)) = this
			recycleSinkAt(this).refs.Add(1)
			return 0
		}),
		cb(func(this uintptr) uintptr { return uintptr(recycleSinkAt(this).refs.Add(1)) }),
		cb(func(this uintptr) uintptr { return uintptr(recycleSinkAt(this).refs.Add(-1)) }),
		ok1, ok2, ok3, ok5, ok4, ok6, ok4, ok6,
		cb(func(this, flags, item uintptr) uintptr {
			if flags&recycleIfPossible == 0 {
				recycleSinkAt(this).refused = true
				return trashAbort
			}
			return 0
		}),
		cb(recyclePostDelete), ok3, ok7, ok3, ok1, ok1, ok1,
	}
}

func recyclePostDelete(this, flags, item, status, created uintptr) uintptr {
	sink := recycleSinkAt(this)
	if hresult(status) == nil && uint32(status) != copyEngineNotHandled {
		if created == 0 {
			sink.permanent = true
		} else if sink.result == "" {
			sink.result = recycledItemPath(created)
		}
	}
	return 0
}

func recycledItemPath(item uintptr) string {
	var name uintptr
	if hresult(comCall2(item, 5, 0x80058000, uintptr(unsafe.Pointer(&name)))) != nil || name == 0 {
		return ""
	}
	defer taskMemoryFree.Call(name)
	length, _, _ := wideStringLength.Call(name)
	return syscall.UTF16ToString(unsafe.Slice((*uint16)(pointer(name)), int(length)))
}

func (sink *recycleSink) outcome(status, abortStatus uintptr, aborted bool) error {
	switch {
	case sink.refused:
		return fmt.Errorf("windows: cannot recycle item: permanent deletion was refused")
	case sink.permanent:
		return fmt.Errorf("windows: Windows unexpectedly deleted the item permanently; it cannot be restored")
	case hresult(status) != nil:
		return hresult(status)
	case hresult(abortStatus) != nil:
		return hresult(abortStatus)
	case aborted:
		return fmt.Errorf("windows: move to Recycle Bin was cancelled")
	case sink.result == "":
		return fmt.Errorf("windows: Shell did not confirm a recycled item")
	}
	return nil
}
