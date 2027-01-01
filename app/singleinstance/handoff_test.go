//go:build darwin || windows || linux

package singleinstance_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/vivaui/viva/app/singleinstance"
)

func TestReplacementHandoffPublicContract(t *testing.T) {
	id := fmt.Sprintf("viva.public.handoff.%d.%d", os.Getpid(), time.Now().UnixNano())
	old, primary, err := singleinstance.SingleInstance(id, nil, func(singleinstance.Launch) {})
	if err != nil || !primary {
		t.Fatalf("primary=%v err=%v", primary, err)
	}
	defer old.Close()
	requests := make(chan *singleinstance.HandoffRequest, 1)
	h, err := old.BeginHandoff(singleinstance.HandoffOptions{PrepareTimeout: 3 * time.Second, CommitTimeout: 3 * time.Second}, func(r *singleinstance.HandoffRequest) { requests <- r })
	if runtime.GOOS != "windows" {
		if !errors.Is(err, singleinstance.ErrHandoffUnsupported) {
			t.Fatalf("handoff on %s: %v", runtime.GOOS, err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	defer h.Cancel()
	h.Arm()
	if pending, err := h.Outcome(); !pending || err != nil {
		t.Fatalf("initial decision pending=%v err=%v", pending, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	claims := make(chan *singleinstance.Instance, 1)
	failures := make(chan error, 1)
	launches := make(chan singleinstance.Launch, 1)
	go func() {
		s, err := singleinstance.JoinHandoff(ctx, id, h.Token(), []string{"prepared"}, 3*time.Second)
		if err != nil {
			failures <- err
			return
		}
		defer s.Close()
		next, err := s.Claim(ctx, func(l singleinstance.Launch) { launches <- l })
		if err != nil {
			failures <- err
			return
		}
		if s.Deadline().IsZero() {
			next.Close()
			failures <- fmt.Errorf("no shared committed deadline")
			return
		}
		claims <- next
	}()
	var request *singleinstance.HandoffRequest
	select {
	case request = <-requests:
	case err := <-failures:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if len(request.Launch.Args) != 1 || request.Launch.Args[0] != "prepared" {
		t.Fatalf("ready=%+v", request.Launch)
	}
	if err := request.Accept(ctx); err != nil {
		t.Fatal(err)
	}
	if err := request.Commit(); err != nil {
		t.Fatal(err)
	}
	old.Close()
	var next *singleinstance.Instance
	select {
	case next = <-claims:
	case err := <-failures:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	defer next.Close()
	if _, primary, err := singleinstance.SingleInstance(id, []string{"forwarded"}, func(singleinstance.Launch) {}); err != nil || primary {
		t.Fatalf("ordinary primary=%v err=%v", primary, err)
	}
	select {
	case l := <-launches:
		if len(l.Args) != 1 || l.Args[0] != "forwarded" {
			t.Fatalf("later launch=%+v", l)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if !h.Committed() || h.Err() != nil {
		t.Fatalf("committed=%v err=%v", h.Committed(), h.Err())
	}
	if pending, err := h.Outcome(); pending || err != nil {
		t.Fatalf("committed decision pending=%v err=%v", pending, err)
	}
}
