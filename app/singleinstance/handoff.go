//go:build darwin || windows || linux

package singleinstance

import (
	"context"
	"errors"
	"time"

	"github.com/vivaui/viva/internal/instance"
)

// ErrHandoffInProgress means a named successor has reserved this application.
// An ordinary launch must exit; it must not open an unclaimed window.
var ErrHandoffInProgress = instance.ErrHandoffInProgress

// ErrHandoffCanceled is an explicit rejection or cancellation before Commit.
var ErrHandoffCanceled = instance.ErrHandoffCanceled

// ErrHandoffCommitted means that the old copy has already committed to exit.
var ErrHandoffCommitted = instance.ErrHandoffCommitted

// ErrHandoffUnsupported reports platforms without cancelable native release waits.
var ErrHandoffUnsupported = instance.ErrHandoffUnsupported

// HandoffOptions bounds two phases without restarting a deadline per retry.
// RequireElevated verifies the peer token on Windows; other platforms cannot
// satisfy it. Preparation starts at Arm or first contact, whichever is first.
type HandoffOptions = instance.HandoffOptions

// Handoff is one primary's negotiation with a single named successor. Token
// identifies it, not the successor's privilege. Arm after the system accepts
// the launch so a user considering a consent prompt consumes no timeout.
// Done closes on cancellation, rejection, timeout or Commit; inspect Err and
// Committed. Cancel is idempotent and cannot reverse Commit once Committed is true.
// Committed may become true while delivery is in flight. Wait for Done or for
// Commit to return before tearing down the old process's protocol resources.
type Handoff = instance.Handoff

// HandoffRequest is delivered on a worker goroutine after peer verification.
// Accept waits for a reservation; do it off the event loop, then arrange for
// the event loop to save state. On save failure Reject. On success Commit and
// exit the old application, releasing its claim only after its windows close.
// Accept and Commit perform bounded I/O and run off the event loop.
// Cancel and Commit have a single winner. A committed old copy must exit even
// if its successor later fails; no process resurrection is promised.
type HandoffRequest struct {
	Launch Launch
	inner  *instance.HandoffRequest
}

// BeginHandoff prepares a session without starting an elevated process. Close
// on the old Instance cancels any uncommitted session. The ready callback must
// not block the application's event loop; it may post work through a Delivery.
// Windows binds a native release event and fixed old-process identity. Other
// platforms return ErrHandoffUnsupported without starting a session.
func (claim *Instance) BeginHandoff(options HandoffOptions, ready func(*HandoffRequest)) (*Handoff, error) {
	if claim == nil || ready == nil {
		return nil, errors.New("singleinstance: a primary and ready handler are required")
	}
	return claim.inner.BeginHandoff(options, func(r *instance.HandoffRequest) {
		ready(&HandoffRequest{Launch: Launch{Args: r.Launch.Args, Elevated: r.Launch.Elevated}, inner: r})
	})
}

// Accept waits for the successor to hold its exclusive claim reservation.
func (r *HandoffRequest) Accept(ctx context.Context) error { return r.inner.Accept(ctx) }

// Reject ends preparation and leaves the old copy running.
func (r *HandoffRequest) Reject(err error) { r.inner.Reject(err) }

// Commit gives the successor permission to acquire after the old copy exits.
// Its decision is irreversible before transport I/O begins. If Committed is
// true the old copy must still exit when Commit returns a delivery error; report
// that error instead of interpreting it as a cancellation. Outcome and Err
// describe the decision, while Commit's return describes its delivery.
func (r *HandoffRequest) Commit() error { return r.inner.Commit() }

// Successor is an accepted copy holding an exclusive reservation. Claim waits
// for Commit and the old claim's release; Close before Claim abandons it.
type Successor struct{ inner *instance.Successor }

// JoinHandoff contacts exactly the named session. It never becomes a primary
// by itself and never retries a canceled session as a fresh application launch.
// ctx needs a deadline. commitTimeout bounds the later Claim wait, starting at
// the committed decision; a caller deadline may shorten it.
func JoinHandoff(ctx context.Context, id, token string, args []string, commitTimeout time.Duration) (*Successor, error) {
	s, err := instance.JoinHandoff(ctx, id, token, args, commitTimeout)
	if err != nil {
		return nil, err
	}
	return &Successor{inner: s}, nil
}

// Claim installs the real handler for all later ordinary launches. It never
// forwards the session arguments to another process or opens a second window.
// After Commit it waits for native release/process exit or cancellation, then
// claims once inside a gate bounded by the same Deadline. No polling occurs.
func (s *Successor) Claim(ctx context.Context, onLaunch func(Launch)) (*Instance, error) {
	if s == nil || onLaunch == nil {
		return nil, errors.New("singleinstance: a successor and launch handler are required")
	}
	i, err := s.inner.Claim(ctx, func(l instance.Launch) { onLaunch(Launch{Args: l.Args, Elevated: l.Elevated}) })
	if err != nil {
		return nil, err
	}
	return &Instance{inner: i}, nil
}

// Close releases the reservation and interrupts any Claim wait.
func (s *Successor) Close() {
	if s != nil {
		s.inner.Close()
	}
}

// Deadline is the absolute committed deadline shared with later execution-lock
// acquisition. It is zero before Claim receives Commit; Claim never renews it.
func (s *Successor) Deadline() time.Time {
	if s == nil {
		return time.Time{}
	}
	return s.inner.Deadline()
}
