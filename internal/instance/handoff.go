//go:build darwin || windows || linux

package instance

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

var (
	ErrHandoffInProgress  = errors.New("instance: a successor has reserved the claim")
	ErrHandoffCanceled    = errors.New("instance: handoff canceled")
	ErrHandoffCommitted   = errors.New("instance: handoff already committed")
	ErrHandoffUnsupported = errors.New("instance: cancellable event-driven handoff is unsupported on this platform")
)

const (
	handoffAccept   byte = 1
	handoffPrepared byte = 2
	handoffCommit   byte = 3
)

// HandoffOptions bounds preparation and the committed acquisition separately.
type HandoffOptions struct {
	RequireElevated bool
	PrepareTimeout  time.Duration
	CommitTimeout   time.Duration
}

// Handoff owns a single successor negotiation. Only Commit permits a new claim.
// Cancel and Commit are serialized; cancellation can never become a later claim.
type Handoff struct {
	mu         sync.Mutex
	token      string
	options    HandoffOptions
	listener   net.Listener
	release    func()
	conn       net.Conn
	stop       func()
	deadline   time.Time
	request    *HandoffRequest
	done       chan struct{}
	err        error
	releaseErr error
	ended      bool
	committed  bool
	released   handoffRelease
}

type HandoffRequest struct {
	Launch    Launch
	h         *Handoff
	accepted  bool
	accepting bool
}

// Successor owns the claim reservation until Claim succeeds or Close cancels it.
type Successor struct {
	mu                  sync.Mutex
	id                  string
	conn                net.Conn
	reservation         net.Listener
	release             func()
	commitTimeout       time.Duration
	serverCommitTimeout time.Duration
	prepareDeadline     time.Time
	commitDeadline      time.Time
	ready               chan struct{}
	receiveErr          error
	stopTimer           func()
	claiming            bool
	closed              bool
	waiter              handoffWait
	lifetime            context.Context
	cancel              context.CancelFunc
}

type handoffRelease interface {
	Signal() error
	Close() error
}
type handoffWait interface {
	Wait(context.Context, time.Time) error
	Close() error
}

func (i *Instance) BeginHandoff(options HandoffOptions, ready func(*HandoffRequest)) (*Handoff, error) {
	if i == nil || ready == nil || options.PrepareTimeout <= 0 || options.CommitTimeout <= 0 {
		return nil, errors.New("instance: handoff needs a primary, handler and positive timeouts")
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.closed {
		return nil, errors.New("instance: claim is closed")
	}
	if i.handoff != nil {
		if i.handoff.Committed() {
			return nil, ErrHandoffCommitted
		}
		select {
		case <-i.handoff.Done():
		default:
			return nil, ErrHandoffInProgress
		}
	}
	var random [24]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(random[:])
	notice, err := newHandoffRelease(token)
	if err != nil {
		return nil, err
	}
	address, err := claimAddress(i.id + ".handoff." + token)
	if err != nil {
		notice.Close()
		return nil, err
	}
	listener, release, stale, err := listen(address)
	stale.close()
	if err != nil {
		notice.Close()
		return nil, err
	}
	h := &Handoff{token: token, options: options, listener: listener, release: release, released: notice, done: make(chan struct{})}
	i.handoff = h
	go h.receive(ready)
	return h, nil
}

func (h *Handoff) Token() string         { return h.token }
func (h *Handoff) Done() <-chan struct{} { return h.done }
func (h *Handoff) Err() error            { h.mu.Lock(); defer h.mu.Unlock(); return h.err }

// ReleaseErr reports release-notification cleanup after the old claim closes.
// It is separate from the irreversible decision returned by Err/Outcome.
func (h *Handoff) ReleaseErr() error { h.mu.Lock(); defer h.mu.Unlock(); return h.releaseErr }

// Committed reports the irreversible decision, which may precede Done while
// its bounded delivery is in flight. Done settles protocol delivery; the caller
// must still join its producers before releasing application resources.
func (h *Handoff) Committed() bool { h.mu.Lock(); defer h.mu.Unlock(); return h.committed }

// Outcome reads the one decision: pending until cancellation, failure or Commit.
// A nil terminal error means committed permission, not a newly painted window.
func (h *Handoff) Outcome() (pending bool, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return !h.ended, h.err
}

// Arm starts the preparation deadline once launch was accepted by the system.
// A peer arriving before Arm starts the same deadline; rearming never extends it.
func (h *Handoff) Arm() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.armLocked()
}

func (h *Handoff) armLocked() {
	if h.ended || !h.deadline.IsZero() {
		return
	}
	h.deadline = time.Now().Add(h.options.PrepareTimeout)
	timer := time.AfterFunc(h.options.PrepareTimeout, func() { h.reject(context.DeadlineExceeded) })
	h.stop = func() { timer.Stop() }
}

func (h *Handoff) Cancel() { h.reject(ErrHandoffCanceled) }
func (h *Handoff) reject(err error) {
	if err == nil {
		err = ErrHandoffCanceled
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ended || h.committed {
		return
	}
	h.finishLocked(err, false)
}

func (h *Handoff) finishLocked(err error, committed bool) {
	if h.ended {
		return
	}
	h.ended, h.committed, h.err = true, committed, err
	if !committed && h.released != nil {
		h.releaseErr = errors.Join(h.releaseErr, h.released.Close())
		h.released = nil
	}
	if h.stop != nil {
		h.stop()
	}
	if h.release != nil {
		h.release()
	} else {
		h.listener.Close()
	}
	if h.conn != nil {
		h.conn.Close()
	}
	close(h.done)
}

func (h *Handoff) receive(ready func(*HandoffRequest)) {
	conn, err := h.listener.Accept()
	if err != nil {
		h.reject(err)
		return
	}
	h.mu.Lock()
	if h.ended {
		h.mu.Unlock()
		conn.Close()
		return
	}
	h.armLocked()
	h.conn = conn
	conn.SetDeadline(h.deadline)
	h.mu.Unlock()
	args, err := readArgs(conn)
	if err != nil {
		h.reject(err)
		return
	}
	elevated, err := handoffPeer(conn)
	if err != nil {
		h.reject(err)
		return
	}
	if h.options.RequireElevated && !elevated {
		h.reject(errors.New("instance: successor is not verified as elevated"))
		return
	}
	// readArgs uses the ordinary short transport deadline. Negotiation uses
	// the one preparation deadline, never a new deadline per protocol step.
	conn.SetDeadline(h.deadline)
	r := &HandoffRequest{Launch: Launch{Args: args, Elevated: elevated}, h: h}
	h.mu.Lock()
	if h.ended {
		h.mu.Unlock()
		return
	}
	h.request = r
	h.mu.Unlock()
	ready(r)
}

// Accept authenticates readiness and waits until this successor holds the
// reservation. It is blocking; never call it while holding an event-loop lock.
func (r *HandoffRequest) Accept(ctx context.Context) error {
	h := r.h
	h.mu.Lock()
	if h.ended {
		err := h.err
		if h.committed {
			err = ErrHandoffCommitted
		}
		h.mu.Unlock()
		return err
	}
	if h.request != r || r.accepting {
		h.mu.Unlock()
		return errors.New("instance: request already accepted")
	}
	r.accepting = true
	conn, deadline := h.conn, h.deadline
	h.mu.Unlock()
	stop := context.AfterFunc(ctx, func() { conn.Close(); h.reject(ctx.Err()) })
	defer stop()
	if err := ctx.Err(); err != nil {
		h.reject(err)
		return err
	}
	conn.SetDeadline(deadline)
	var acceptance [17]byte
	acceptance[0] = handoffAccept
	binary.BigEndian.PutUint64(acceptance[1:9], uint64(deadline.UnixNano()))
	binary.BigEndian.PutUint64(acceptance[9:], uint64(h.options.CommitTimeout))
	_, writeErr := conn.Write(acceptance[:])
	if err := writeErr; err != nil {
		h.reject(err)
		return err
	}
	var ack [1]byte
	if _, err := io.ReadFull(conn, ack[:]); err != nil {
		h.reject(err)
		return err
	}
	if ack[0] != handoffPrepared {
		h.reject(ErrHandoffCanceled)
		return ErrHandoffCanceled
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ended {
		return h.err
	}
	r.accepted = true
	return nil
}

func (r *HandoffRequest) Reject(err error) { r.h.reject(err) }

// Commit decides under the lifecycle lock, then delivers without holding it.
// Once Committed is true the old copy must exit even if delivery fails: a write
// failure cannot prove that the peer saw no bytes. The returned transport error
// must be reported; it never turns the decision back into a canceled session.
func (r *HandoffRequest) Commit() error {
	h := r.h
	h.mu.Lock()
	if h.committed {
		h.mu.Unlock()
		return ErrHandoffCommitted
	}
	if h.ended {
		err := h.err
		h.mu.Unlock()
		return err
	}
	if !r.accepted || h.request != r {
		h.mu.Unlock()
		return errors.New("instance: successor has not accepted the reservation")
	}
	if !time.Now().Before(h.deadline) {
		h.finishLocked(context.DeadlineExceeded, false)
		h.mu.Unlock()
		return context.DeadlineExceeded
	}
	h.committed = true
	if h.stop != nil {
		h.stop()
	}
	deadline := time.Now().Add(h.options.CommitTimeout)
	conn := h.conn
	h.mu.Unlock()
	conn.SetWriteDeadline(deadline)
	var committed [9]byte
	committed[0] = handoffCommit
	binary.BigEndian.PutUint64(committed[1:], uint64(deadline.UnixNano()))
	n, err := conn.Write(committed[:])
	if n != len(committed) {
		if err == nil {
			err = io.ErrShortWrite
		}
	}
	h.mu.Lock()
	h.finishLocked(nil, true)
	h.mu.Unlock()
	return err
}

func JoinHandoff(ctx context.Context, id, token string, args []string, commitTimeout time.Duration) (*Successor, error) {
	if !handoffSupported {
		return nil, ErrHandoffUnsupported
	}
	if len(token) != 48 || commitTimeout <= 0 {
		return nil, errors.New("instance: invalid handoff token or timeout")
	}
	if _, err := hex.DecodeString(token); err != nil {
		return nil, err
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		return nil, errors.New("instance: joining a handoff requires a deadline")
	}
	address, err := claimAddress(id + ".handoff." + token)
	if err != nil {
		return nil, err
	}
	conn, err := dialClaim(ctx, address)
	if err != nil {
		return nil, err
	}
	ok = false
	var waiter handoffWait
	defer func() {
		if !ok {
			conn.Close()
			if waiter != nil {
				waiter.Close()
			}
		}
	}()
	// Pin the old process before sending the request. Its later response proves
	// that this authenticated pipe peer was alive after the handle was opened;
	// a reused PID cannot become the identity we wait for.
	waiter, err = bindHandoffWait(conn, token)
	if err != nil {
		return nil, err
	}
	conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if err := writeArgs(conn, args); err != nil {
		return nil, err
	}
	var command [1]byte
	if _, err := io.ReadFull(conn, command[:]); err != nil {
		return nil, errors.Join(ErrHandoffCanceled, err)
	}
	if command[0] != handoffAccept {
		return nil, ErrHandoffCanceled
	}
	var timing [16]byte
	if _, err := io.ReadFull(conn, timing[:]); err != nil {
		return nil, err
	}
	serverDeadline := time.Unix(0, int64(binary.BigEndian.Uint64(timing[:8])))
	serverCommit := time.Duration(binary.BigEndian.Uint64(timing[8:]))
	if serverCommit <= 0 {
		return nil, errors.New("instance: invalid commit deadline")
	}
	if serverDeadline.Before(deadline) {
		deadline = serverDeadline
	}
	commitTimeout = min(commitTimeout, serverCommit)
	conn.SetDeadline(deadline)
	claimAddr, err := claimAddress(id)
	if err != nil {
		return nil, err
	}
	lifetime, cancel := context.WithCancel(context.Background())
	s := &Successor{id: id, conn: conn, waiter: waiter, lifetime: lifetime, cancel: cancel, commitTimeout: commitTimeout, serverCommitTimeout: serverCommit, prepareDeadline: deadline, ready: make(chan struct{})}
	preparedCtx, preparedCancel := context.WithDeadline(ctx, deadline)
	defer preparedCancel()
	err = claimGateContext(preparedCtx, claimAddr, func() error {
		if err := preparedCtx.Err(); err != nil {
			return err
		}
		l, release, err := reserveClaim(preparedCtx, claimAddr)
		if err == nil {
			s.reservation, s.release = l, release
			go drainReservation(l)
		}
		return err
	})
	if err != nil {
		s.Close()
		return nil, err
	}
	if _, err := conn.Write([]byte{handoffPrepared}); err != nil {
		s.Close()
		return nil, err
	}
	ok = true
	go s.awaitCommit()
	return s, nil
}

// One receiver owns the protocol even if the caller postpones Claim. A rejected
// or timed-out successor releases its reservation without needing another call.
func (s *Successor) awaitCommit() {
	s.conn.SetDeadline(s.prepareDeadline)
	var frame [9]byte
	_, err := io.ReadFull(s.conn, frame[:])
	if err == nil && frame[0] != handoffCommit {
		err = ErrHandoffCanceled
	}
	s.mu.Lock()
	if err == nil && !s.closed {
		serverDeadline := time.Unix(0, int64(binary.BigEndian.Uint64(frame[1:])))
		committedAt := serverDeadline.Add(-s.serverCommitTimeout)
		s.commitDeadline = minTime(serverDeadline, committedAt.Add(s.commitTimeout))
		timer := time.AfterFunc(max(time.Duration(0), time.Until(s.commitDeadline)), s.Close)
		s.stopTimer = func() { timer.Stop() }
	} else {
		if err == nil {
			err = ErrHandoffCanceled
		}
		s.receiveErr = errors.Join(ErrHandoffCanceled, err)
	}
	close(s.ready)
	s.mu.Unlock()
	if err != nil {
		s.Close()
	}
}

// Claim waits for the explicit Commit, then claims without ever forwarding the
// handoff arguments again. Its reservation excludes ordinary launchers.
func (s *Successor) Claim(ctx context.Context, handler func(Launch)) (*Instance, error) {
	if handler == nil {
		return nil, errors.New("instance: a successor launch handler is required")
	}
	s.mu.Lock()
	if s.closed || s.claiming {
		s.mu.Unlock()
		return nil, ErrHandoffCanceled
	}
	s.claiming = true
	s.mu.Unlock()
	defer s.Close()
	stop := context.AfterFunc(ctx, func() { s.Close() })
	defer stop()
	select {
	case <-s.ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	s.mu.Lock()
	deadline, receiveErr := s.commitDeadline, s.receiveErr
	s.mu.Unlock()
	if receiveErr != nil {
		return nil, receiveErr
	}
	if caller, ok := ctx.Deadline(); ok && caller.Before(deadline) {
		deadline = caller
	}
	s.mu.Lock()
	s.commitDeadline = deadline
	s.mu.Unlock()
	address, err := claimAddress(s.id)
	if err != nil {
		return nil, err
	}
	waitCtx, waitCancel := context.WithDeadline(ctx, deadline)
	defer waitCancel()
	var stopLife func() bool
	if s.lifetime != nil {
		stopLife = context.AfterFunc(s.lifetime, waitCancel)
		defer stopLife()
	}
	if s.waiter == nil {
		return nil, ErrHandoffCanceled
	}
	if err := s.waiter.Wait(waitCtx, deadline); err != nil {
		return nil, err
	}
	var claim *Instance
	err = claimGateContext(waitCtx, address, func() error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed {
			return ErrHandoffCanceled
		}
		if err := waitCtx.Err(); err != nil {
			return err
		}
		if !time.Now().Before(deadline) {
			return context.DeadlineExceeded
		}
		l, release, stale, err := listen(address)
		stale.close()
		if err != nil {
			return err
		}
		claim = &Instance{id: s.id, listener: l, address: address, release: release, done: make(chan struct{})}
		go claim.serve(handler)
		return nil
	})
	if err != nil && claim != nil {
		claim.Close()
		claim = nil
	}
	return claim, err
}

func (s *Successor) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	if s.cancel != nil {
		s.cancel()
	}
	if s.stopTimer != nil {
		s.stopTimer()
	}
	s.conn.Close()
	if s.waiter != nil {
		s.waiter.Close()
	}
	if s.release != nil {
		s.release()
	} else if s.reservation != nil {
		s.reservation.Close()
	}
}

// claimReleased signals only after the old listener and its server have ended.
// The successor binds its native wait before acknowledging preparation.
func (h *Handoff) claimReleased() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.released != nil {
		h.releaseErr = errors.Join(h.releaseErr, h.released.Signal(), h.released.Close())
		h.released = nil
	}
}

func listenUnreserved(address string) (listener net.Listener, release func(), stale staleClaim, err error) {
	if !handoffSupported {
		return listen(address)
	}
	err = claimGate(address, func() error {
		reserved, e := claimAddress("handoff-reservation:" + address)
		if e != nil {
			return e
		}
		ctx, cancel := context.WithTimeout(context.Background(), ioDeadline)
		defer cancel()
		if conn, e := dialClaim(ctx, reserved); e == nil {
			conn.Close()
			return ErrHandoffInProgress
		} else if !absentReservation(e) {
			return e
		}
		listener, release, stale, e = listen(address)
		return e
	})
	if err != nil && listener != nil {
		if release != nil {
			release()
		} else {
			listener.Close()
		}
		listener, release = nil, nil
	}
	return
}

// Deadline is the committed deadline shared with later application resource
// acquisition, such as an execution mutex. It remains valid after Claim.
func (s *Successor) Deadline() time.Time { s.mu.Lock(); defer s.mu.Unlock(); return s.commitDeadline }

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func reserveClaim(ctx context.Context, address string) (net.Listener, func(), error) {
	reserved, err := claimAddress("handoff-reservation:" + address)
	if err != nil {
		return nil, nil, err
	}
	for attempt := 0; attempt < 2; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		l, release, stale, err := listen(reserved)
		if err == nil {
			return l, release, nil
		}
		conn, probeErr := dialClaim(ctx, reserved)
		if conn != nil {
			conn.Close()
		}
		if !absentReservation(probeErr) {
			stale.close()
			return nil, nil, ErrHandoffInProgress
		}
		discard(reserved, stale)
		stale.close()
	}
	return nil, nil, ErrHandoffInProgress
}

func drainReservation(l net.Listener) {
	for {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		conn.Close()
	}
}
