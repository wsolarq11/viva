//go:build darwin || windows || linux

package instance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

func handoffPrimary(t *testing.T) (*Instance, string) {
	t.Helper()
	if !handoffSupported {
		t.Skip("native event-driven handoff explicitly unsupported")
	}
	isolate(t)
	id := fmt.Sprintf("viva.handoff.%d.%d", os.Getpid(), time.Now().UnixNano())
	i, primary, err := Claim(id, nil, false, func(Launch) {})
	if err != nil || !primary {
		t.Fatalf("primary=%v err=%v", primary, err)
	}
	t.Cleanup(i.Close)
	return i, id
}

func acceptedSuccessor(t *testing.T, i *Instance, id string) (*Handoff, *HandoffRequest, *Successor) {
	return acceptedSuccessorWithin(t, i, id, 3*time.Second)
}

func acceptedSuccessorWithin(t *testing.T, i *Instance, id string, commitTimeout time.Duration) (*Handoff, *HandoffRequest, *Successor) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	ready := make(chan *HandoffRequest, 1)
	h, err := i.BeginHandoff(HandoffOptions{PrepareTimeout: 3 * time.Second, CommitTimeout: commitTimeout}, func(r *HandoffRequest) { ready <- r })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Cancel)
	h.Arm()
	joined := make(chan *Successor, 1)
	failed := make(chan error, 1)
	go func() {
		s, err := JoinHandoff(ctx, id, h.Token(), []string{"ready"}, 3*time.Second)
		if err != nil {
			failed <- err
		} else {
			joined <- s
		}
	}()
	var r *HandoffRequest
	select {
	case r = <-ready:
	case err := <-failed:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if len(r.Launch.Args) != 1 || r.Launch.Args[0] != "ready" {
		t.Fatalf("launch=%+v", r.Launch)
	}
	if err := r.Accept(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case s := <-joined:
		t.Cleanup(s.Close)
		return h, r, s
	case err := <-failed:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	return nil, nil, nil
}

func TestHandoffCommitReservesClaimAndRetainsLaunchHandler(t *testing.T) {
	i, id := handoffPrimary(t)
	h, r, s := acceptedSuccessor(t, i, id)
	for range 3 {
		other, primary, err := Claim(id, nil, false, func(Launch) { t.Error("ordinary claimant took reservation") })
		if other != nil {
			other.Close()
		}
		if primary || !errors.Is(err, ErrHandoffInProgress) {
			t.Fatalf("primary=%v err=%v", primary, err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	acquired := make(chan *Instance, 1)
	failed := make(chan error, 1)
	launches := make(chan Launch, 1)
	go func() {
		next, err := s.Claim(ctx, func(l Launch) { launches <- l })
		if err != nil {
			failed <- err
		} else {
			acquired <- next
		}
	}()
	if err := r.Commit(); err != nil {
		t.Fatal(err)
	}
	h.Cancel()
	if !h.Committed() || h.Err() != nil {
		t.Fatalf("committed=%v err=%v", h.Committed(), h.Err())
	}
	select {
	case next := <-acquired:
		next.Close()
		t.Fatal("acquired before old claim closed")
	default:
	}
	i.Close()
	var next *Instance
	select {
	case next = <-acquired:
	case err := <-failed:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	defer next.Close()
	if _, primary, err := Claim(id, []string{"ordinary"}, false, func(Launch) {}); err != nil || primary {
		t.Fatalf("forward: primary=%v err=%v", primary, err)
	}
	select {
	case l := <-launches:
		if len(l.Args) != 1 || l.Args[0] != "ordinary" {
			t.Fatalf("launch=%+v", l)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func TestHandoffCanceledSuccessorCannotTakeOverAfterOldExit(t *testing.T) {
	for _, reason := range []string{"cancel", "save failure"} {
		t.Run(reason, func(t *testing.T) {
			i, id := handoffPrimary(t)
			h, r, s := acceptedSuccessor(t, i, id)
			if reason == "cancel" {
				h.Cancel()
			} else {
				r.Reject(errors.New("save failed"))
			}
			if h.Committed() || h.Err() == nil {
				t.Fatalf("outcome committed=%v err=%v", h.Committed(), h.Err())
			}
			i.Close()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if next, err := s.Claim(ctx, func(Launch) {}); err == nil || next != nil {
				if next != nil {
					next.Close()
				}
				t.Fatalf("canceled successor=%v err=%v", next, err)
			}
			fresh, primary, err := Claim(id, nil, false, func(Launch) {})
			if err != nil || !primary {
				t.Fatalf("fresh primary=%v err=%v", primary, err)
			}
			fresh.Close()
		})
	}
}

func TestHandoffPreparationDeadlineCannotBeRearmed(t *testing.T) {
	i, id := handoffPrimary(t)
	ready := make(chan *HandoffRequest, 1)
	h, err := i.BeginHandoff(HandoffOptions{PrepareTimeout: 20 * time.Millisecond, CommitTimeout: time.Second}, func(r *HandoffRequest) { ready <- r })
	if err != nil {
		t.Fatal(err)
	}
	h.Arm()
	h.Arm()
	select {
	case <-h.Done():
	case <-time.After(time.Second):
		t.Fatal("timeout did not settle")
	}
	if !errors.Is(h.Err(), context.DeadlineExceeded) || h.Committed() {
		t.Fatalf("outcome=%v", h.Err())
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if s, err := JoinHandoff(ctx, id, h.Token(), nil, time.Second); err == nil || s != nil {
		t.Fatalf("late join=%v err=%v", s, err)
	}
}

func TestHandoffCommittedDeadlineIncludesLateClaimAndFollowingLocks(t *testing.T) {
	i, id := handoffPrimary(t)
	h, r, s := acceptedSuccessorWithin(t, i, id, 40*time.Millisecond)
	before := time.Now()
	if err := r.Commit(); err != nil {
		t.Fatal(err)
	}
	<-s.ready
	deadline := s.Deadline()
	if deadline.Before(before) || deadline.After(before.Add(100*time.Millisecond)) {
		t.Fatalf("server deadline=%s start=%s", deadline, before)
	}
	<-time.After(time.Until(deadline) + 10*time.Millisecond)
	i.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if claim, err := s.Claim(ctx, func(Launch) {}); claim != nil || err == nil {
		if claim != nil {
			claim.Close()
		}
		t.Fatalf("late claim=%v err=%v", claim, err)
	}
	if !h.Committed() {
		t.Fatal("expiry undid committed decision")
	}
	fresh, primary, err := Claim(id, nil, false, func(Launch) {})
	if err != nil || !primary {
		t.Fatalf("reservation leaked primary=%v err=%v", primary, err)
	}
	fresh.Close()
}

func TestHandoffCommitAndCancelHaveOneWinner(t *testing.T) {
	for range 8 {
		i, id := handoffPrimary(t)
		h, r, s := acceptedSuccessor(t, i, id)
		committed := make(chan error, 1)
		canceled := make(chan struct{})
		go func() { committed <- r.Commit() }()
		go func() { h.Cancel(); close(canceled) }()
		err := <-committed
		<-canceled
		i.Close()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		next, claimErr := s.Claim(ctx, func(Launch) {})
		cancel()
		if h.Committed() {
			if err != nil || claimErr != nil || next == nil {
				t.Fatalf("commit winner err=%v claimErr=%v", err, claimErr)
			}
		} else {
			if err == nil || claimErr == nil || next != nil {
				t.Fatalf("cancel winner err=%v claimErr=%v", err, claimErr)
			}
		}
		if next != nil {
			next.Close()
		}
	}
}
