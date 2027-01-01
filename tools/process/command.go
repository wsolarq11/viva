// Package process owns a Windows process from native creation through output
// completion. A non-inheritable kill-on-close job is supplied to CreateProcess
// itself; there is no interval in which a running process is outside its job.
package process

import (
	"errors"
	"io"
	"os"
)

var ErrUnsupported = errors.New("process: native process custody is unsupported on this platform")

// Command is a single executable invocation. Args excludes argv[0]. A nil Env
// inherits the caller's environment; a non-nil Env replaces it. Paths and
// arguments are passed as data, without a shell. Nil streams use the null device.
// The job permits one active process, rejecting ordinary child creation. This
// is for commands that do not delegate process creation to an external broker;
// broker-created processes outside the job are not owned by this API. Wait
// joins the root and streams without relying on job completion notifications.
// Stdin is a file so teardown never depends on canceling an arbitrary Reader.
// Supplied output writers must eventually return from Write.
type Command struct {
	Path   string
	Args   []string
	Dir    string
	Env    []string
	Stdin  *os.File
	Stdout io.Writer
	Stderr io.Writer
}
