//go:build windows

package windows

import (
	"runtime"
	"strings"
	"testing"
	"unsafe"
)

func TestRecycleSinkRejectsPermanentDeletionBeforeItRuns(t *testing.T) {
	for _, tc := range []struct {
		flags  uintptr
		refuse bool
	}{{0, true}, {recycleIfPossible, false}, {recycleIfPossible | 1, false}} {
		sink := newRecycleSink()
		status := comCall2(uintptr(unsafe.Pointer(sink)), 11, tc.flags, 0)
		if (status == trashAbort) != tc.refuse || sink.refused != tc.refuse {
			t.Fatalf("flags=%x status=%x refused=%v", tc.flags, status, sink.refused)
		}
		sink.close()
		runtime.KeepAlive(sink)
	}
}

func TestRecycleSinkRequiresPositiveRecycleResult(t *testing.T) {
	for _, tc := range []struct {
		name    string
		post    uintptr
		aborted bool
		want    string
	}{
		{"fallback before item recursion", copyEngineNotHandled, false, "did not confirm"},
		{"permanent delete detected", 0, false, "unexpectedly deleted"},
		{"shell failure", 0x80004005, false, "did not confirm"},
		{"aborted", copyEngineNotHandled, true, "cancelled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sink := newRecycleSink()
			defer sink.close()
			comCall4(uintptr(unsafe.Pointer(sink)), 12, recycleIfPossible, 0, tc.post, 0)
			if err := sink.outcome(0, 0, tc.aborted); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("outcome = %v, want %s", err, tc.want)
			}
		})
	}
	sink := &recycleSink{result: "C:\\$Recycle.Bin\\fixture"}
	if err := sink.outcome(0, 0, false); err != nil {
		t.Fatal(err)
	}
	if err := sink.outcome(0x80004005, 0, false); err == nil {
		t.Fatal("operation failure hidden by a result")
	}
	if err := sink.outcome(0, 0x80004005, false); err == nil {
		t.Fatal("aborted-status query failure hidden")
	}
}

func TestRecycleCapacityPreflightUsesWindowsMiBRounding(t *testing.T) {
	for _, tc := range []struct{ total, mib uint64 }{{0, 0}, {40 << 30, 4096}, {80 << 30, 6144}, {160939618304, 9722}} {
		if got := defaultRecycleCapacity(tc.total); got != tc.mib<<20 {
			t.Fatalf("total=%d capacity=%d want=%d MiB", tc.total, got, tc.mib)
		}
	}
}
