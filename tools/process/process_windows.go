package process

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

const attributeJobList = 0x0002000d

// Process owns one root process, its job and all stream-copy workers.
// Wait may be called more than once, and Kill may run concurrently with Wait.
type Process struct {
	mu      sync.Mutex
	job     windows.Handle
	process windows.Handle
	pid     int
	done    chan struct{}
	code    int
	err     error
	streams streams
}

func Start(c Command) (*Process, error) {
	n, err := prepare(c)
	if err != nil {
		return nil, err
	}
	p := &Process{done: make(chan struct{}), code: -1}
	if err = p.streams.prepare(c); err != nil {
		return nil, errors.Join(err, p.streams.abort())
	}
	err = p.create(n)
	if p.process == 0 {
		return nil, errors.Join(err, p.streams.abort())
	}
	p.streams.start(p.Kill)
	initial := errors.Join(err, p.streams.closeChildren())
	go p.collect(initial)
	if err != nil {
		killErr := p.Kill()
		_, waitErr := p.Wait()
		return nil, errors.Join(killErr, waitErr)
	}
	return p, nil
}

func (p *Process) PID() int { return p.pid }

// Done closes after the process, stream workers and owned handles have ended.
// Wait then reads the same immutable result without starting another waiter.
func (p *Process) Done() <-chan struct{} { return p.done }

func (p *Process) Kill() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.job == 0 {
		return nil
	}
	return windows.TerminateJobObject(p.job, 1)
}

// Wait returns the child exit code separately from lifecycle errors. A nonzero
// child exit code is not itself a wait error. All stream workers and owned
// handles have ended before Wait returns, including on Kill and output failure.
func (p *Process) Wait() (int, error) { <-p.done; return p.code, p.err }

func (p *Process) collect(initial error) {
	status, err := windows.WaitForSingleObject(p.process, windows.INFINITE)
	if err == nil && status != windows.WAIT_OBJECT_0 {
		err = fmt.Errorf("process: unexpected wait status %d", status)
	}
	var code uint32
	if err == nil {
		err = windows.GetExitCodeProcess(p.process, &code)
	}
	p.mu.Lock()
	closeErr := windows.CloseHandle(p.job)
	p.job = 0
	p.mu.Unlock()
	if err == nil {
		p.code = int(code)
	}
	p.err = errors.Join(initial, err, closeErr, p.streams.wait(), windows.CloseHandle(p.process))
	close(p.done)
}

func (p *Process) create(n nativeCommand) (result error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	defer func() {
		if job != 0 {
			result = errors.Join(result, windows.CloseHandle(job))
		}
	}()
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS
	limits.BasicLimitInformation.ActiveProcessLimit = 1
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return err
	}
	attributes, err := windows.NewProcThreadAttributeList(2)
	if err != nil {
		return err
	}
	defer attributes.Delete()
	jobs := []windows.Handle{job}
	if err = attributes.Update(attributeJobList, unsafe.Pointer(&jobs[0]), unsafe.Sizeof(jobs[0])); err != nil {
		return err
	}
	handles, err := p.inherit()
	if err != nil {
		return err
	}
	defer func() {
		for _, h := range handles {
			result = errors.Join(result, windows.CloseHandle(h))
		}
	}()
	if err = attributes.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), uintptr(len(handles))*unsafe.Sizeof(handles[0])); err != nil {
		return err
	}
	si := windows.StartupInfoEx{ProcThreadAttributeList: attributes.List()}
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Flags = windows.STARTF_USESTDHANDLES
	si.StdInput, si.StdOutput, si.StdErr = handles[0], handles[1], handles[2]
	var environment *uint16
	if n.env != nil {
		environment = &n.env[0]
	}
	pi := windows.ProcessInformation{}
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_NO_WINDOW)
	if err = windows.CreateProcess(n.path, n.line, nil, nil, true, flags, environment, n.dir, &si.StartupInfo, &pi); err != nil {
		return err
	}
	runtime.KeepAlive(jobs)
	runtime.KeepAlive(handles)
	p.job, p.process, p.pid = job, pi.Process, int(pi.ProcessId)
	job = 0
	return windows.CloseHandle(pi.Thread)
}

func (p *Process) inherit() ([]windows.Handle, error) {
	handles := make([]windows.Handle, 0, 3)
	for _, file := range p.streams.child {
		var handle windows.Handle
		err := windows.DuplicateHandle(windows.CurrentProcess(), windows.Handle(file.Fd()), windows.CurrentProcess(), &handle, 0, true, windows.DUPLICATE_SAME_ACCESS)
		if err != nil {
			for _, h := range handles {
				err = errors.Join(err, windows.CloseHandle(h))
			}
			return nil, err
		}
		handles = append(handles, handle)
	}
	return handles, nil
}
