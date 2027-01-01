//go:build windows

package instance

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestHandoffCrossProcessReservationAndHandler(t *testing.T) {
	if id := os.Getenv("VIVA_HANDOFF_TEST_ID"); id != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		s, err := JoinHandoff(ctx, id, os.Getenv("VIVA_HANDOFF_TEST_TOKEN"), []string{"successor"}, 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		finished := make(chan struct{}, 1)
		claim, err := s.Claim(ctx, func(l Launch) {
			if len(l.Args) == 1 && l.Args[0] == "finish" {
				finished <- struct{}{}
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		defer claim.Close()
		select {
		case <-finished:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		return
	}
	i, id := handoffPrimary(t)
	requests := make(chan *HandoffRequest, 1)
	h, err := i.BeginHandoff(HandoffOptions{PrepareTimeout: 5 * time.Second, CommitTimeout: 3 * time.Second}, func(r *HandoffRequest) { requests <- r })
	if err != nil {
		t.Fatal(err)
	}
	defer h.Cancel()
	h.Arm()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHandoffCrossProcessReservationAndHandler$")
	cmd.Env = append(os.Environ(), "VIVA_HANDOFF_TEST_ID="+id, "VIVA_HANDOFF_TEST_TOKEN="+h.Token())
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	}()
	var r *HandoffRequest
	select {
	case r = <-requests:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := r.Accept(ctx); err != nil {
		t.Fatal(err)
	}
	if other, primary, err := Claim(id, nil, false, func(Launch) {}); other != nil || primary || !errors.Is(err, ErrHandoffInProgress) {
		if other != nil {
			other.Close()
		}
		t.Fatalf("reservation primary=%v err=%v", primary, err)
	}
	if err := r.Commit(); err != nil {
		t.Fatal(err)
	}
	i.Close()
	for {
		claim, primary, err := Claim(id, []string{"finish"}, false, func(Launch) {})
		if claim != nil {
			claim.Close()
			t.Fatal("parent stole successor claim")
		}
		if err == nil && !primary {
			break
		}
		if !errors.Is(err, ErrHandoffInProgress) {
			t.Fatalf("forward=%v primary=%v", err, primary)
		}
		select {
		case <-time.After(10 * time.Millisecond):
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("successor: %v\n%s", err, output.String())
	}
}
