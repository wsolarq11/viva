//go:build windows

package winpkg

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The probe executes only the generated ownership function, silently, against
// disposable links. It does not install, touch desktop links or change registry.
func TestShortcutOwnershipReadsRealLinksWithoutAMarker(t *testing.T) {
	makensis, err := Find()
	if err != nil {
		t.Skipf("NSIS unavailable: %v", err)
	}
	dir := t.TempDir()
	installed := filepath.Join(dir, "安装 Unicode")
	if err := os.MkdirAll(installed, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(installed, "owned.exe")
	other := filepath.Join(installed, "other.exe")
	for _, path := range []string{target, other} {
		if err := os.WriteFile(path, []byte("not executed"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	invalid := filepath.Join(dir, "invalid.lnk")
	if err := os.WriteFile(invalid, []byte("not a shortcut"), 0o600); err != nil {
		t.Fatal(err)
	}
	quote := func(path string) string {
		value, err := text("probe", path)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	script := sample()
	script.Executable = "owned.exe"
	function := extractMacroFunction(t, generate(t, script), "${un}ShortcutOwnership")
	exe, result := filepath.Join(dir, "probe.exe"), filepath.Join(dir, "result")
	var source strings.Builder
	fmt.Fprintf(&source, "Unicode true\nName \"Probe\"\nOutFile \"%s\"\nRequestExecutionLevel user\nSilentInstall silent\nInstallDir \"%s\"\n!include LogicLib.nsh\n!define APP_EXE \"owned.exe\"\n%s\nSection\n", quote(exe), quote(installed), function)
	for _, fixture := range []struct{ name, target, args string }{{"legacy", target, ""}, {"arguments", target, "--other"}, {"unrelated", other, ""}} {
		fmt.Fprintf(&source, "CreateShortcut \"%s\" \"%s\" \"%s\"\n", quote(filepath.Join(dir, fixture.name+".lnk")), quote(fixture.target), fixture.args)
	}
	fmt.Fprintf(&source, "FileOpen $9 \"%s\" w\n", quote(result))
	for _, name := range []string{"legacy", "arguments", "unrelated", "missing", "invalid"} {
		fmt.Fprintf(&source, "Push \"%s\"\nCall ShortcutOwnership\nFileWrite $9 \"$0\"\n", quote(filepath.Join(dir, name+".lnk")))
	}
	fmt.Fprintf(&source, "Delete \"%s\"\nPush \"%s\"\nCall ShortcutOwnership\nFileWrite $9 \"$0\"\nFileClose $9\nSectionEnd\n", quote(target), quote(filepath.Join(dir, "legacy.lnk")))
	nsi := filepath.Join(dir, "probe.nsi")
	if err := os.WriteFile(nsi, []byte(source.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(makensis, "-INPUTCHARSET", "UTF8", "-NOCD", "-V2", nsi).CombinedOutput(); err != nil {
		t.Fatalf("compile: %v\n%s", err, out)
	}
	if out, err := exec.Command(exe).CombinedOutput(); err != nil {
		t.Fatalf("probe: %v\n%s", err, out)
	}
	got, err := os.ReadFile(result)
	if err != nil || string(got) != "122021" {
		t.Fatalf("ownership=%q err=%v, want legacy=1,args=2,other=2,missing=0,invalid=2,missingTarget=1", got, err)
	}
}
