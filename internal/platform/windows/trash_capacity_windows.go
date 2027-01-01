//go:build windows

package windows

import (
	"errors"
	"fmt"
	"strings"
	"syscall"
	"unsafe"

	winapi "golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// ErrRecycleUnsupported means a volume has no usable Recycle Bin.
var ErrRecycleUnsupported = errors.New("windows: volume has no usable Recycle Bin")

func recycleCapacity(path string) (uint64, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	mount, volume := make([]uint16, 32768), make([]uint16, 32768)
	if ok, _, _ := kernel.NewProc("GetVolumePathNameW").Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&mount[0])), uintptr(len(mount))); ok == 0 {
		return 0, ErrRecycleUnsupported
	}
	if ok, _, _ := kernel.NewProc("GetVolumeNameForVolumeMountPointW").Call(uintptr(unsafe.Pointer(&mount[0])), uintptr(unsafe.Pointer(&volume[0])), uintptr(len(volume))); ok == 0 {
		return 0, ErrRecycleUnsupported
	}
	keyPath, err := recycleVolumeKey(syscall.UTF16ToString(volume))
	if err != nil {
		return 0, err
	}
	capacity, configured, err := configuredRecycleCapacity(keyPath)
	if err != nil || configured {
		return capacity, err
	}
	var total uint64
	if ok, _, err := kernel.NewProc("GetDiskFreeSpaceExW").Call(uintptr(unsafe.Pointer(&mount[0])), 0, uintptr(unsafe.Pointer(&total)), 0); ok == 0 {
		return 0, fmt.Errorf("windows: read Recycle Bin capacity: %w", err)
	}
	return defaultRecycleCapacity(total), nil
}

// recycleVolumeKey accepts the exact volume GUID path returned by Windows.
func recycleVolumeKey(volume string) (string, error) {
	name, ok := strings.CutPrefix(volume, "\\\\?\\Volume")
	if !ok || !strings.HasSuffix(name, "\\") {
		return "", ErrRecycleUnsupported
	}
	name = strings.TrimSuffix(name, "\\")
	if _, err := winapi.GUIDFromString(name); err != nil {
		return "", ErrRecycleUnsupported
	}
	return "Software\\Microsoft\\Windows\\CurrentVersion\\Explorer\\BitBucket\\Volume\\" + name, nil
}

func configuredRecycleCapacity(path string) (uint64, bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	defer key.Close()
	return readRecycleCapacity(key)
}

type recycleSettings interface {
	GetIntegerValue(string) (uint64, uint32, error)
}

func readRecycleCapacity(key recycleSettings) (uint64, bool, error) {
	nuke, typ, err := key.GetIntegerValue("NukeOnDelete")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return 0, false, err
	}
	if err == nil && (typ != registry.DWORD || nuke != 0) {
		return 0, false, ErrRecycleUnsupported
	}
	capacity, typ, err := key.GetIntegerValue("MaxCapacity")
	if errors.Is(err, registry.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	if typ != registry.DWORD {
		return 0, false, fmt.Errorf("windows: malformed Recycle Bin capacity")
	}
	return capacity << 20, true, nil
}

// Windows' default capacity is 10% of the first 40 GiB and 5% above it,
// rounded down to MiB. This is a preflight, not a transaction or reservation.
func defaultRecycleCapacity(total uint64) uint64 {
	first := min(total, 40<<30)
	return ((first/10 + (total-first)/20) >> 20) << 20
}
