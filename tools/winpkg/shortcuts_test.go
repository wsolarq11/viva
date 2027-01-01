package winpkg

import (
	"strings"
	"testing"
)

func TestShortcutOwnershipIsSharedByInstallUpgradeAndUninstall(t *testing.T) {
	for _, scope := range []string{ScopeUser, ScopeMachine} {
		script := sample()
		script.Scope = scope
		generated := generate(t, script)
		if strings.Contains(generated, `"DesktopShortcut"`) {
			t.Fatal("registry marker remains an ownership authority")
		}
		for _, want := range []string{
			`!insertmacro ShortcutOwnership ""`, `!insertmacro ShortcutOwnership "un."`,
			`Call ShortcutOwnership`, `Call un.ShortcutOwnership`, `SHGetPathFromIDListEx`,
			`CompareStringOrdinal`, `$1->10(w .r6`, `${AndIf} $6 == ""`,
		} {
			if !strings.Contains(generated, want) {
				t.Fatalf("%s lacks %q", scope, want)
			}
		}
		create := generated[strings.Index(generated, "Function CreateDesktopShortcut"):]
		if !strings.Contains(create[:strings.Index(create, "FunctionEnd")], "${If} $0 == 2\n    Return") {
			t.Fatal("desktop creation overwrites unknown links")
		}
		uninstall := generated[strings.Index(generated, `Section "Uninstall"`):]
		if strings.Count(uninstall, "Call un.ShortcutOwnership") != 2 || strings.Count(uninstall, "${If} $0 == 1") != 2 {
			t.Fatal("both shortcut removals must require live ownership")
		}
	}
}
