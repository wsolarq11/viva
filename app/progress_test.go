//go:build darwin || windows || linux

package app

import (
	"errors"
	"testing"
)

type progressHost struct {
	fakeHost
	unknown bool
}

func (host *progressHost) SetProgressIndeterminate() error { host.unknown = true; return nil }

func TestIndeterminateProgressIsAnOptionalNativeHostCapability(t *testing.T) {
	host := &progressHost{}
	application := &Application{host: host}
	if err := application.SetProgressIndeterminate(); err != nil || !host.unknown {
		t.Fatalf("indeterminate not forwarded: %v", err)
	}
	application.SetProgress(0)
	if host.progress != 0 {
		t.Fatal("zero is not a normal fraction")
	}
	for _, application := range []*Application{nil, {}, {host: &fakeHost{}}} {
		if !errors.Is(application.SetProgressIndeterminate(), ErrUnsupported) {
			t.Fatal("host without native capability must report unsupported")
		}
	}
}
