//go:build windows

package document

import (
	"os"
	"testing"

	"golang.org/x/sys/windows"
)

func preventSave(t *testing.T, path string) error {
	t.Helper()
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	// Permit revision reads but deny replacement, even when running as an
	// administrator. Directory chmod does not control Windows write access.
	handle, err := windows.CreateFile(name, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := windows.CloseHandle(handle); err != nil {
			t.Error(err)
		}
	})
	return os.ErrPermission
}
