Unicode true
RequestExecutionLevel user
Name "Railpunch ${VERSION}"
OutFile "${OUTPUT}"
VIProductVersion "${FILEVERSION}"
VIAddVersionKey /LANG=1033 "ProductName" "Railpunch"
VIAddVersionKey /LANG=1033 "FileDescription" "Railpunch Installer"
VIAddVersionKey /LANG=1033 "FileVersion" "${VERSION}"
VIAddVersionKey /LANG=1033 "LegalCopyright" "Copyright Railpunch"
SetCompressor zlib
AutoCloseWindow true
ShowInstDetails nevershow
!include FileFunc.nsh
!include LogicLib.nsh
Page instfiles
Section
  InitPluginsDir
  SetOutPath "$PLUGINSDIR"
  File /r "${PAYLOAD}/*"
  ${GetParameters} $0
  ClearErrors
  ${If} $0 == "--install-only"
    ExecWait '"$SYSDIR\cmd.exe" /D /C install.cmd --install-only' $1
  ${ElseIf} $0 == ""
    ExecWait '"$SYSDIR\cmd.exe" /D /C install.cmd' $1
  ${Else}
    SetErrorLevel 2
    Quit
  ${EndIf}
  IfErrors failed
  SetErrorLevel $1
  Goto done
  failed:
    SetErrorLevel 1
    Abort
  done:
  SetOutPath "$TEMP"
SectionEnd
