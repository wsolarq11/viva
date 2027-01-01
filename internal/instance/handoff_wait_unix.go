//go:build darwin || linux

package instance

import (
	"context"
	"net"
)

const handoffSupported = false

// Unix handoff is explicitly unavailable until its owner supplies cancelable
// identity-bound release notifications. Ordinary single-instance stays intact.
func newHandoffRelease(string) (handoffRelease, error)             { return nil, ErrHandoffUnsupported }
func bindHandoffWait(net.Conn, string) (handoffWait, error)        { return nil, ErrHandoffUnsupported }
func claimGateContext(context.Context, string, func() error) error { return ErrHandoffUnsupported }
