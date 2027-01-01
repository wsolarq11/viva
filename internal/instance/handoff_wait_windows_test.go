//go:build windows

package instance

import (
	"context"
	"errors"
	"testing"
	"time"
)

func holdClaimGate(t *testing.T, address string) func() {
	t.Helper()
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	t.Cleanup(cancel)
	go func() { done <- claimGateContext(ctx, address, func() error { close(entered); <-release; return nil }) }()
	<-entered
	return func() {
		close(release)
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

func TestHandoffGateHonorsCancellationAndSharedDeadline(t *testing.T) {
	i, id := handoffPrimary(t)
	_, request, s := acceptedSuccessorWithin(t, i, id, 60*time.Millisecond)
	address, err := claimAddress(id)
	if err != nil {
		t.Fatal(err)
	}
	release := holdClaimGate(t, address)
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := claimGateContext(ctx, address, func() error { t.Error("canceled gate executed"); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := request.Commit(); err != nil {
		t.Fatal(err)
	}
	i.Close()
	start := time.Now()
	claim, err := s.Claim(context.Background(), func(Launch) {})
	if claim != nil {
		claim.Close()
		t.Fatal("claim crossed held gate")
	}
	if err == nil {
		t.Fatal("held gate ignored committed deadline")
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Fatal("gate restarted a fixed wait budget")
	}
}

func TestHandoffCloseInterruptsNativeReleaseWait(t *testing.T) {
	i, id := handoffPrimary(t)
	_, request, s := acceptedSuccessor(t, i, id)
	if err := request.Commit(); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		claim, err := s.Claim(context.Background(), func(Launch) {})
		if claim != nil {
			claim.Close()
		}
		result <- err
	}()
	// Old claim stays open. Close must signal the native cancellation wait.
	s.Close()
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("closed successor acquired")
		}
	case <-time.After(time.Second):
		t.Fatal("native release wait did not cancel")
	}
}
