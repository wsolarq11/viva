package winpkg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWaitPolicyNeverForcesOrRenamesRunningApplication(t *testing.T) {
	script := sample()
	script.RunningAppPolicy = RunningAppWait
	text := generate(t, script)
	for _, forbidden := range []string{"RmShutdown", "CloseRunningApp", `Rename "$INSTDIR\${APP_EXE}"`, `Rename "$0"`} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("wait policy contains %q", forbidden)
		}
	}
	for _, required := range []string{`!insertmacro CheckRunning ""`, `!insertmacro CheckRunning "un."`, `Call ${un}IsAppRunning`, `IDRETRY check_running`, `SetErrorLevel 1`} {
		if !strings.Contains(text, required) {
			t.Fatalf("wait policy lacks %q", required)
		}
	}
	start := strings.Index(text, "Function ${un}WaitForAppClosed")
	end := strings.Index(text[start:], "FunctionEnd")
	body := text[start : start+end]
	if !strings.Contains(body, "${If} ${Silent}\n    Pop $0\n    SetErrorLevel 1\n    Abort") {
		t.Fatal("silent operation bypasses running check")
	}
	script.RunningAppPolicy = 99
	if _, err := script.Generate(); err == nil {
		t.Fatal("invalid policy accepted")
	}
}

// Compile only: the resulting installer is never executed by this test.
func TestWaitPolicyBuildsWithNSIS(t *testing.T) {
	if _, err := Find(); err != nil {
		t.Skipf("NSIS unavailable: %v", err)
	}
	for _, scope := range []string{ScopeUser, ScopeMachine} {
		for _, extra := range []bool{false, true} {
			dir := t.TempDir()
			script := buildable(t, dir)
			script.Output = filepath.Join(dir, "setup.exe")
			script.Scope = scope
			script.RunningAppPolicy = RunningAppWait
			if extra {
				script.Files = []ExtraFile{{Source: script.Program, Destination: "runtime.dll"}}
			}
			result, err := Build(script)
			if err != nil {
				t.Fatalf("%s extra=%v wait policy did not compile: %v", scope, extra, err)
			}
			if len(result.Warnings) != 0 {
				t.Fatalf("%s extra=%v warnings: %v", scope, extra, result.Warnings)
			}
			if raw, err := os.ReadFile(script.Output); err != nil || len(raw) < 2 || string(raw[:2]) != "MZ" {
				t.Fatalf("%s extra=%v missing PE output: %v", scope, extra, err)
			}
		}
	}
}

func TestFileWritableIsGeneratedOnlyForExtraFiles(t *testing.T) {
	for _, policy := range []RunningAppPolicy{RunningAppForce, RunningAppWait} {
		script := sample()
		script.RunningAppPolicy = policy
		if strings.Contains(generate(t, script), "Function EnsureFileWritable") {
			t.Fatalf("policy=%v emits an unused function without extra files", policy)
		}
		script.Files = []ExtraFile{{Source: "/tmp/p/runtime.dll", Destination: "runtime.dll"}}
		generated := generate(t, script)
		body := functionBody(t, generated, "Function EnsureFileWritable")
		if !strings.Contains(generated, "Call EnsureFileWritable") || !strings.Contains(body, `Delete "$0"`) {
			t.Fatalf("policy=%v does not guard extra file replacement", policy)
		}
		if policy == RunningAppWait && (strings.Contains(body, "Rename") || !strings.Contains(body, "SetErrorLevel 1")) {
			t.Fatal("wait policy must fail without renaming a locked extra file")
		}
	}
}
