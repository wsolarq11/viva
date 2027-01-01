//go:build darwin || windows || linux

package instance

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"sync"
	"testing"
	"time"
)

type signaledHandoffConn struct {
	net.Conn
	started chan struct{}
	once    sync.Once
}

func (c *signaledHandoffConn) Write(p []byte) (int, error) {
	c.once.Do(func() { close(c.started) })
	return c.Conn.Write(p)
}

func blockedHandoff(t *testing.T) (*Handoff, *HandoffRequest, *signaledHandoffConn, net.Conn) {
	t.Helper()
	server, client := net.Pipe()
	t.Cleanup(func() { server.Close(); client.Close() })
	conn := &signaledHandoffConn{Conn: server, started: make(chan struct{})}
	h := &Handoff{conn: conn, release: func() {}, done: make(chan struct{}), deadline: time.Now().Add(30 * time.Second), options: HandoffOptions{PrepareTimeout: 30 * time.Second, CommitTimeout: time.Second}}
	r := &HandoffRequest{h: h}
	h.request = r
	return h, r, conn, client
}

func cancelWithoutWaitingForPeer(t *testing.T, h *Handoff, conn net.Conn) {
	t.Helper()
	returned := make(chan struct{})
	go func() { h.Cancel(); close(returned) }()
	select {
	case <-returned:
	case <-time.After(500 * time.Millisecond):
		conn.Close()
		<-returned
		t.Fatal("Cancel waited for blocked transport I/O")
	}
}

func TestHandoffCancelInterruptsAcceptWithNonReadingPeer(t *testing.T) {
	h, r, conn, _ := blockedHandoff(t)
	result := make(chan error, 1)
	go func() { result <- r.Accept(context.Background()) }()
	select {
	case <-conn.started:
	case <-time.After(time.Second):
		t.Fatal("Accept never entered Write")
	}
	cancelWithoutWaitingForPeer(t, h, conn)
	if h.Committed() {
		t.Fatal("canceled Accept became committed")
	}
	if pending, err := h.Outcome(); pending || !errors.Is(err, ErrHandoffCanceled) {
		t.Fatalf("canceled outcome pending=%v err=%v", pending, err)
	}
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("blocked Accept succeeded after cancellation")
		}
	case <-time.After(time.Second):
		t.Fatal("Accept not interrupted")
	}
}

func TestHandoffCancelReturnsDuringIrreversibleCommitWrite(t *testing.T) {
	h, r, conn, peer := blockedHandoff(t)
	r.accepted = true
	result := make(chan error, 1)
	go func() { result <- r.Commit() }()
	select {
	case <-conn.started:
	case <-time.After(time.Second):
		t.Fatal("Commit never entered Write")
	}
	cancelWithoutWaitingForPeer(t, h, conn)
	if !h.Committed() {
		t.Fatal("Cancel reversed the already linearized commit")
	}
	if pending, _ := h.Outcome(); !pending {
		t.Fatal("delivery settled before the blocked write returned")
	}
	peer.Close()
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("lost delivery error")
		}
	case <-time.After(time.Second):
		t.Fatal("Commit write remained blocked")
	}
	if pending, err := h.Outcome(); pending || err != nil {
		t.Fatalf("committed decision changed pending=%v err=%v", pending, err)
	}
}

type partialHandoffConn struct {
	net.Conn
	failure error
}

func (c partialHandoffConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p[:4])
	if err != nil {
		return n, err
	}
	return n, c.failure
}

func TestHandoffPartialCommitCannotAuthorizeSuccessor(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	want := errors.New("partial transport write")
	h := &Handoff{conn: partialHandoffConn{Conn: server, failure: want}, release: func() {}, done: make(chan struct{}), deadline: time.Now().Add(time.Second), options: HandoffOptions{CommitTimeout: time.Second}}
	r := &HandoffRequest{h: h, accepted: true}
	h.request = r
	s := &Successor{conn: client, prepareDeadline: time.Now().Add(time.Second), commitTimeout: time.Second, ready: make(chan struct{}), release: func() {}}
	go s.awaitCommit()
	if err := r.Commit(); !errors.Is(err, want) {
		t.Fatalf("delivery err=%v", err)
	}
	select {
	case <-s.ready:
	case <-time.After(time.Second):
		t.Fatal("successor did not reject partial frame")
	}
	if claim, err := s.Claim(context.Background(), func(Launch) {}); claim != nil || !errors.Is(err, ErrHandoffCanceled) {
		t.Fatalf("partial frame authorized claim=%v err=%v", claim, err)
	}
	if !h.Committed() {
		t.Fatal("transport failure rewound the old decision")
	}
}

func TestHandoffShorterSuccessorBudgetStartsAtCommitDecision(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	decided := time.Now().Add(-2 * time.Second)
	serverDeadline := decided.Add(3 * time.Second)
	s := &Successor{conn: client, prepareDeadline: time.Now().Add(time.Second), serverCommitTimeout: 3 * time.Second, commitTimeout: time.Second, ready: make(chan struct{})}
	go s.awaitCommit()
	var frame [9]byte
	frame[0] = handoffCommit
	binary.BigEndian.PutUint64(frame[1:], uint64(serverDeadline.UnixNano()))
	if _, err := server.Write(frame[:]); err != nil {
		t.Fatal(err)
	}
	<-s.ready
	defer s.Close()
	if got, want := s.Deadline(), decided.Add(time.Second); !got.Equal(want) {
		t.Fatalf("deadline=%s want=%s", got, want)
	}
	if claim, err := s.Claim(context.Background(), func(Launch) {}); claim != nil || err == nil {
		if claim != nil {
			claim.Close()
		}
		t.Fatalf("late decision claim=%v err=%v", claim, err)
	}
}
