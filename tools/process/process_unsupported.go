//go:build !windows

package process

// Process is unavailable on platforms without native creation-time custody.
type Process struct{}

func Start(Command) (*Process, error)  { return nil, ErrUnsupported }
func (*Process) PID() int              { return 0 }
func (*Process) Done() <-chan struct{} { done := make(chan struct{}); close(done); return done }
func (*Process) Kill() error           { return ErrUnsupported }
func (*Process) Wait() (int, error)    { return -1, ErrUnsupported }
