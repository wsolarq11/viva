package winpkg

// Shortcut ownership is a live target-and-arguments fact, shared by install
// and uninstall. This also recognizes shortcuts made by earlier installers
// which did not persist a registry marker. Unknown links are left untouched.
const shortcutOwnership = `!macro ShortcutOwnership un
; Input: shortcut path on stack. Output $0: 0 absent, 1 owned, 2 other/unknown.
; Do not Resolve: inspecting a link must not search for or launch its target.
Function ${un}ShortcutOwnership
  Pop $0
  Push $1
  Push $2
  Push $3
  Push $4
  Push $5
  Push $6
  Push $7
  Push $8
  Push $9
  StrCpy $9 $0
  StrCpy $0 2
  StrCpy $1 0
  StrCpy $2 0
  StrCpy $4 0
  StrCpy $7 0
  ${IfNot} ${FileExists} "$9"
    StrCpy $0 0
    Goto shortcut_done
  ${EndIf}
  System::Call 'ole32::CoInitializeEx(p 0, i 2) i.r3'
  ${If} $3 < 0
    Goto shortcut_done
  ${EndIf}
  StrCpy $7 1
  System::Call 'ole32::CoCreateInstance(g "{00021401-0000-0000-C000-000000000046}", p 0, i 1, g "{000214F9-0000-0000-C000-000000000046}", *p.r1) i.r3'
  ${If} $3 != 0
  ${OrIf} $1 P= 0
    Goto shortcut_done
  ${EndIf}
  System::Call '$1->0(g "{0000010b-0000-0000-C000-000000000046}", *p.r2) i.r3'
  ${If} $3 != 0
  ${OrIf} $2 P= 0
    Goto shortcut_done
  ${EndIf}
  System::Call '$2->5(w r9, i 0) i.r3'
  ${If} $3 != 0
    Goto shortcut_done
  ${EndIf}
  ; IShellLinkW.GetIDList + SHGetPathFromIDListEx avoids GetPath's MAX_PATH cap.
  System::Call '$1->4(*p.r4) i.r3'
  ${If} $3 != 0
  ${OrIf} $4 P= 0
    Goto shortcut_done
  ${EndIf}
  System::Call 'shell32::SHGetPathFromIDListEx(p r4, w .r6, i ${NSIS_MAX_STRLEN}, i 0) i.r3'
  ${If} $3 == 0
    Goto shortcut_done
  ${EndIf}
  ; NSIS GetFullPathName also expands long names and fails for missing files.
  ; Normalize lexically with Win32 so an old link still belongs to an app
  ; whose executable has already been removed. Never accept a short buffer.
  System::Call 'kernel32::GetFullPathNameW(w "$INSTDIR\${APP_EXE}", i ${NSIS_MAX_STRLEN}, w .r8, p 0) i.r3'
  ${If} $3 == 0
  ${OrIf} $3 >= ${NSIS_MAX_STRLEN}
    Goto shortcut_done
  ${EndIf}
  System::Call 'kernel32::CompareStringOrdinal(w r6, i -1, w r8, i -1, i 1) i.r3'
  ${If} $3 != 2
    Goto shortcut_done
  ${EndIf}
  ; Only an empty argument string is owned. A truncated non-empty string is
  ; still non-empty, so GetArguments cannot turn a different launch into ours.
  System::Call '$1->10(w .r6, i ${NSIS_MAX_STRLEN}) i.r3'
  ${If} $3 == 0
  ${AndIf} $6 == ""
    StrCpy $0 1
  ${EndIf}
  shortcut_done:
  ${If} $4 P<> 0
    System::Call 'ole32::CoTaskMemFree(p r4)'
  ${EndIf}
  ${If} $2 P<> 0
    System::Call '$2->2()'
  ${EndIf}
  ${If} $1 P<> 0
    System::Call '$1->2()'
  ${EndIf}
  ${If} $7 == 1
    System::Call 'ole32::CoUninitialize()'
  ${EndIf}
  Pop $9
  Pop $8
  Pop $7
  Pop $6
  Pop $5
  Pop $4
  Pop $3
  Pop $2
  Pop $1
FunctionEnd
!macroend
!insertmacro ShortcutOwnership ""
!insertmacro ShortcutOwnership "un."
`
