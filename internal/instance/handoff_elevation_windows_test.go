//go:build windows

package instance

import (
	"context"
	"errors"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestHandoffRequiresVerifiedElevatedSameUserPeer(t *testing.T) {
	for _, kind := range []string{"not elevated", "unknown token", "foreign user"} {
		t.Run(kind, func(t *testing.T) {
			i, id := handoffPrimary(t)
			originalElevated, originalSID := processElevated, processUserSID
			t.Cleanup(func() { processElevated, processUserSID = originalElevated, originalSID })
			ready := make(chan *HandoffRequest, 1)
			h, err := i.BeginHandoff(HandoffOptions{RequireElevated: true, PrepareTimeout: time.Second, CommitTimeout: time.Second}, func(r *HandoffRequest) { ready <- r })
			if err != nil {
				t.Fatal(err)
			}
			defer h.Cancel()
			h.Arm()
			switch kind {
			case "not elevated":
				processElevated = func(uint32) (bool, error) { return false, nil }
			case "unknown token":
				processElevated = func(uint32) (bool, error) { return false, errors.New("token unavailable") }
			case "foreign user":
				sid, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
				if err != nil {
					t.Fatal(err)
				}
				processUserSID = func(uint32) (*windows.SID, error) { return sid, nil }
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			s, joinErr := JoinHandoff(ctx, id, h.Token(), []string{"spoofed"}, time.Second)
			if s != nil || joinErr == nil {
				if s != nil {
					s.Close()
				}
				t.Fatalf("unverified successor=%v err=%v", s, joinErr)
			}
			select {
			case <-h.Done():
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if h.Err() == nil || h.Committed() || len(ready) != 0 {
				t.Fatalf("unverified request accepted err=%v committed=%v", h.Err(), h.Committed())
			}
		})
	}
}
