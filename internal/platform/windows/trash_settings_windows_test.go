//go:build windows

package windows

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestRecycleVolumeKeyUsesExactWindowsGUIDPath(t *testing.T) {
	sep := string(rune(92))
	id := "{12345678-1234-1234-1234-123456789abc}"
	volume := sep + sep + "?" + sep + "Volume" + id + sep
	want := strings.Join([]string{"Software", "Microsoft", "Windows", "CurrentVersion", "Explorer", "BitBucket", "Volume", id}, sep)
	if got, err := recycleVolumeKey(volume); err != nil || got != want {
		t.Fatalf("volume=%q key=%q want=%q err=%v", volume, got, want, err)
	}
	for _, invalid := range []string{"", "C:" + sep, strings.TrimSuffix(volume, sep), sep + "?Volume" + id, strings.Replace(volume, id, "{invalid}", 1), volume + "child"} {
		if _, err := recycleVolumeKey(invalid); !errors.Is(err, ErrRecycleUnsupported) {
			t.Fatalf("invalid volume %q accepted: %v", invalid, err)
		}
	}
}

type recycleSetting struct {
	value uint64
	typ   uint32
	err   error
}
type recordedRecycleSettings struct {
	values map[string]recycleSetting
	names  []string
}

func (key *recordedRecycleSettings) GetIntegerValue(name string) (uint64, uint32, error) {
	key.names = append(key.names, name)
	if value, ok := key.values[name]; ok {
		return value.value, value.typ, value.err
	}
	return 0, 0, registry.ErrNotExist
}

func TestRecyclePreflightReadsPermanentDeleteAndCapacitySettings(t *testing.T) {
	for _, tc := range []struct {
		name             string
		values           map[string]recycleSetting
		want             uint64
		configured, fail bool
		names            []string
	}{
		{"default", nil, 0, false, false, []string{"NukeOnDelete", "MaxCapacity"}},
		{"configured", map[string]recycleSetting{"NukeOnDelete": {0, registry.DWORD, nil}, "MaxCapacity": {123, registry.DWORD, nil}}, 123 << 20, true, false, []string{"NukeOnDelete", "MaxCapacity"}},
		{"permanent mode", map[string]recycleSetting{"NukeOnDelete": {1, registry.DWORD, nil}}, 0, false, true, []string{"NukeOnDelete"}},
		{"malformed mode", map[string]recycleSetting{"NukeOnDelete": {0, registry.QWORD, nil}}, 0, false, true, []string{"NukeOnDelete"}},
		{"unreadable mode", map[string]recycleSetting{"NukeOnDelete": {0, 0, errors.New("denied")}}, 0, false, true, []string{"NukeOnDelete"}},
		{"malformed capacity", map[string]recycleSetting{"MaxCapacity": {123, registry.QWORD, nil}}, 0, false, true, []string{"NukeOnDelete", "MaxCapacity"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := &recordedRecycleSettings{values: tc.values}
			got, configured, err := readRecycleCapacity(key)
			if got != tc.want || configured != tc.configured || (err != nil) != tc.fail || !reflect.DeepEqual(key.names, tc.names) {
				t.Fatalf("value=%d configured=%v err=%v names=%v", got, configured, err, key.names)
			}
		})
	}
}
