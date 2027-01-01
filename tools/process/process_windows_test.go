package process_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/vivaui/viva/tools/process"
	"golang.org/x/sys/windows"
)

func helperCommand(t *testing.T, mode string) process.Command {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return process.Command{Path: exe, Args: []string{"-test.run=^TestNativeChild$", "--", mode}}
}

func TestNativeChild(t *testing.T) {
	args := os.Args
	var mode string
	for i, arg := range args {
		if arg == "--" && i+1 < len(args) {
			mode = args[i+1]
			args = args[i+2:]
			break
		}
	}
	if mode == "" {
		return
	}
	switch mode {
	case "facts":
		cwd, err := os.Getwd()
		if err != nil {
			os.Exit(91)
		}
		limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
		err = windows.QueryInformationJobObject(0, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)), nil)
		if err != nil || limits.BasicLimitInformation.LimitFlags&windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE == 0 || limits.BasicLimitInformation.ActiveProcessLimit != 1 {
			os.Exit(92)
		}
		json.NewEncoder(os.Stdout).Encode(struct {
			Dir   string
			Args  []string
			Value string
		}{cwd, args, os.Getenv("PROCESS_VALUE")})
		fmt.Fprint(os.Stderr, "stderr complete")
		os.Exit(7)
	case "stream":
		for {
			fmt.Fprint(os.Stdout, strings.Repeat("stdout", 200))
			fmt.Fprint(os.Stderr, strings.Repeat("stderr", 200))
			time.Sleep(time.Millisecond)
		}
	case "stdin":
		if _, err := io.Copy(os.Stdout, os.Stdin); err != nil {
			os.Exit(93)
		}
		os.Exit(0)
	case "deny":
		exe, _ := os.Executable()
		for _, flags := range []uint32{windows.CREATE_NO_WINDOW, windows.CREATE_NO_WINDOW | windows.CREATE_BREAKAWAY_FROM_JOB} {
			cmd := exec.Command(exe, "-test.run=^TestNativeChild$", "--", "stdin")
			cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags, HideWindow: true}
			if err := cmd.Start(); err == nil {
				cmd.Process.Kill()
				cmd.Wait()
				os.Exit(94)
			}
		}
		os.Exit(0)
	case "parent":
		exe, _ := os.Executable()
		ready := &signalOutput{ready: make(chan struct{})}
		p, err := process.Start(process.Command{Path: exe, Args: []string{"-test.run=^TestNativeChild$", "--", "stream"}, Stdout: ready})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(95)
		}
		select {
		case <-ready.ready:
		case <-time.After(5 * time.Second):
			p.Kill()
			p.Wait()
			os.Exit(97)
		}
		fmt.Fprintln(os.Stdout, p.PID())
		var one [1]byte
		os.Stdin.Read(one[:])
		os.Exit(0)
	}
	os.Exit(96)
}

func waitProcess(t *testing.T, p *process.Process) (int, error) {
	t.Helper()
	select {
	case <-p.Done():
		return p.Wait()
	case <-time.After(10 * time.Second):
		p.Kill()
		code, err := p.Wait()
		t.Fatalf("native process did not finish: code=%d err=%v", code, err)
		return code, err
	}
}

func TestNativeCommandPreservesArgumentsEnvironmentAndStreams(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "space 'quote 中文")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	c := helperCommand(t, "facts")
	c.Dir = dir
	executable, err := os.ReadFile(c.Path)
	if err != nil {
		t.Fatal(err)
	}
	c.Path = filepath.Join(dir, "child 'quoted 中文.exe")
	if err := os.WriteFile(c.Path, executable, 0700); err != nil {
		t.Fatal(err)
	}
	want := []string{"", "space value", `quote"value`, `trailing \`, `单引号'value`}
	c.Args = append(c.Args, want...)
	c.Env = append(os.Environ(), "PROCESS_VALUE=old", "process_value=last")
	var out, errOut bytes.Buffer
	c.Stdout, c.Stderr = &out, &errOut
	p, err := process.Start(c)
	if err != nil {
		t.Fatal(err)
	}
	code, err := waitProcess(t, p)
	if err != nil || code != 7 {
		t.Fatalf("code=%d err=%v", code, err)
	}
	var got struct {
		Dir   string
		Args  []string
		Value string
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Dir != dir || got.Value != "last" || strings.Join(got.Args, "|") != strings.Join(want, "|") || errOut.String() != "stderr complete" {
		t.Fatalf("facts=%+v stderr=%q", got, errOut.String())
	}
	if again, err := p.Wait(); err != nil || again != code {
		t.Fatalf("repeated Wait=%d %v", again, err)
	}
	if err := p.Kill(); err != nil {
		t.Fatal(err)
	}
}

type readyOutput struct {
	buffer bytes.Buffer
	ready  chan struct{}
	once   sync.Once
}

type signalOutput struct {
	ready chan struct{}
	once  sync.Once
}

func (w *signalOutput) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.ready) })
	return len(p), nil
}

func (w *readyOutput) Write(p []byte) (int, error) {
	n, err := w.buffer.Write(p)
	w.once.Do(func() { close(w.ready) })
	return n, err
}

func TestKillJoinsContinuousOutput(t *testing.T) {
	out := &readyOutput{ready: make(chan struct{})}
	c := helperCommand(t, "stream")
	c.Stdout, c.Stderr = out, out
	p, err := process.Start(c)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-out.ready:
	case <-time.After(10 * time.Second):
		p.Kill()
		p.Wait()
		t.Fatal("child output not ready")
	}
	if err := p.Kill(); err != nil {
		t.Fatal(err)
	}
	code, err := waitProcess(t, p)
	if err != nil || code == 0 || out.buffer.Len() == 0 {
		t.Fatalf("code=%d bytes=%d err=%v", code, out.buffer.Len(), err)
	}
}

type failedOutput struct{ cause error }

func (w failedOutput) Write([]byte) (int, error) { return 0, w.cause }
func TestOutputFailureTerminatesAndWaits(t *testing.T) {
	cause := errors.New("copy denied")
	c := helperCommand(t, "stream")
	c.Stdout = failedOutput{cause}
	p, err := process.Start(c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := waitProcess(t, p); !errors.Is(err, cause) {
		t.Fatalf("copy failure lost: %v", err)
	}
}

func TestNativeCreationRejectsDescendants(t *testing.T) {
	p, err := process.Start(helperCommand(t, "deny"))
	if err != nil {
		t.Fatal(err)
	}
	if code, err := waitProcess(t, p); err != nil || code != 0 {
		t.Fatalf("descendant policy: code=%d err=%v", code, err)
	}
}

func TestParentCrashClosesNonInheritedJob(t *testing.T) {
	c := helperCommand(t, "parent")
	cmd := exec.Command(c.Path, c.Args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW, HideWindow: true}
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		input.Close()
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	}()
	line, err := bufio.NewReader(output).ReadString('\n')
	if err != nil {
		input.Close()
		cmd.Wait()
		t.Fatalf("parent: %v %s", err, errOut.String())
	}
	pid, err := strconv.ParseUint(strings.TrimSpace(line), 10, 32)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("parent was not terminated")
	}
	if status, err := windows.WaitForSingleObject(handle, 10000); err != nil || status != windows.WAIT_OBJECT_0 {
		t.Fatalf("child survived owner exit: status=%d err=%v", status, err)
	}
}

func TestStartRejectsInvalidInputWithoutStarting(t *testing.T) {
	for _, c := range []process.Command{{}, {Path: "missing-viva-test-command"}, {Path: "bad\x00path"}} {
		if p, err := process.Start(c); err == nil || p != nil {
			t.Fatalf("invalid command accepted: %+v", c)
		}
	}
	for _, entry := range []string{"", "x", "missing-equals", "A=bad\x00value"} {
		c := helperCommand(t, "stdin")
		c.Env = []string{entry}
		if p, err := process.Start(c); err == nil || p != nil {
			t.Fatalf("invalid env accepted: %q", entry)
		}
	}
}

func TestNativeStdinRemainsOwnedByCaller(t *testing.T) {
	path := filepath.Join(t.TempDir(), "input")
	if err := os.WriteFile(path, []byte("stdin complete"), 0600); err != nil {
		t.Fatal(err)
	}
	input, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	c := helperCommand(t, "stdin")
	c.Stdin = input
	var output bytes.Buffer
	c.Stdout = &output
	p, err := process.Start(c)
	if err != nil {
		t.Fatal(err)
	}
	if code, err := waitProcess(t, p); err != nil || code != 0 || output.String() != "stdin complete" {
		t.Fatalf("code=%d out=%q err=%v", code, output.String(), err)
	}
	if _, err := input.Stat(); err != nil {
		t.Fatalf("caller input was closed: %v", err)
	}
}

func TestNativeNilAndEmptyEnvironmentsDiffer(t *testing.T) {
	t.Setenv("PROCESS_VALUE", "inherited")
	for _, env := range [][]string{nil, {}} {
		c := helperCommand(t, "facts")
		c.Env = env
		var output bytes.Buffer
		c.Stdout = &output
		p, err := process.Start(c)
		if err != nil {
			t.Fatal(err)
		}
		if code, err := waitProcess(t, p); err != nil || code != 7 {
			t.Fatalf("code=%d err=%v", code, err)
		}
		var facts struct{ Value string }
		if err := json.Unmarshal(output.Bytes(), &facts); err != nil {
			t.Fatal(err)
		}
		want := ""
		if env == nil {
			want = "inherited"
		}
		if facts.Value != want {
			t.Fatalf("env=%v value=%q want=%q", env, facts.Value, want)
		}
	}
}
