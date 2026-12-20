; MyGo installs per user and restores InstallLocation from HKCU. A path
; left by a previous elevated install can be readable but not writable.
; Check the directory ACL without creating probe files while the user types.
Function CheckInstallDirectory
  Push $0
  Push $1
  StrCpy $0 "$INSTDIR"
  StrCpy $1 6 ; FILE_ADD_FILE | FILE_ADD_SUBDIRECTORY
  parent:
    IfFileExists "$0\." check
    StrCpy $1 4 ; only need to create a subdirectory in an existing ancestor
    ${GetParent} "$0" $0
    StrCmp $0 "" denied parent
  check:
    System::Call 'kernel32::CreateFileW(w r0, i r1, i 7, p 0, i 3, i 0x02000000, p 0) p.r1'
    StrCmp $1 -1 denied
    System::Call 'kernel32::CloseHandle(p r1)'
    ClearErrors
    Goto done
  denied:
    SetErrors
  done:
    Pop $1
    Pop $0
FunctionEnd

!macro customInit
  ReadRegStr $0 HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\dev.opensolid.desktop" "InstallLocation"
  StrCmp $0 $INSTDIR 0 useSelected
  Call CheckInstallDirectory
  IfErrors 0 useSelected
  StrCpy $INSTDIR "$LOCALAPPDATA\Programs\openSolid"
  useSelected:
!macroend

Function .onVerifyInstDir
  Call CheckInstallDirectory
  IfErrors 0 +2
  Abort
FunctionEnd
