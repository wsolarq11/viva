package winpkg

// RunningAppPolicy controls install and uninstall while an app is running.
type RunningAppPolicy uint8

const (
	// RunningAppForce preserves interactive Restart Manager shutdown.
	RunningAppForce RunningAppPolicy = iota
	// RunningAppWait asks the user to quit and retry, never requests shutdown,
	// aborts silent operation if running or unknown, and never renames locked files.
	RunningAppWait
)

const waitForUserExit = `Function ${un}WaitForAppClosed
  Push $0
  check_running:
  Call ${un}IsAppRunning
  ${If} $0 == 0
    Pop $0
    Return
  ${EndIf}
  ${If} ${Silent}
    Pop $0
    SetErrorLevel 1
    Abort
  ${EndIf}
  ${If} $0 == 2
    MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "$(CHECK_APP_FAILED)" /SD IDCANCEL IDRETRY check_running
  ${Else}
    MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "$(CLOSE_APP_QUIT)" /SD IDCANCEL IDRETRY check_running
  ${EndIf}
  Pop $0
  SetErrorLevel 1
  Abort
FunctionEnd
`
