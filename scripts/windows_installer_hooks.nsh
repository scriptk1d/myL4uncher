; SPDX-License-Identifier: MIT
; Custom NSIS lifecycle hooks for myL4uncher Windows installer & uninstaller.
; 1. Preserves the user's original portable directory as the default $INSTDIR when
;    InstallLocation is not yet in HKCU, while keeping MUI_PAGE_DIRECTORY interactive
;    whenever /S is not requested.
; 2. Gracefully stops any running background tray myl4uncher.exe before overwriting,
;    and pre-renames myl4uncher.exe -> myl4uncher.exe.old during silent (/S) upgrades.

!macro customInit
  Push $0
  Push $1
  Push $2

  StrCpy $1 "$WINDIR\Sysnative\WindowsPowerShell\v1.0\powershell.exe"
  IfFileExists $1 myl4_init_ps_ready 0
  StrCpy $1 "$SYSDIR\WindowsPowerShell\v1.0\powershell.exe"
  myl4_init_ps_ready:
  IfFileExists $1 0 myl4_init_done

  InitPluginsDir

  StrCmp $INSTDIR "$LOCALAPPDATA\Programs\myL4uncher" 0 myl4_after_dir_detect
  IfFileExists "$INSTDIR\myl4uncher.exe" myl4_after_dir_detect 0
  FileOpen $2 "$PLUGINSDIR\detect-orig-dir.ps1" w
  FileWrite $2 "$$ErrorActionPreference = 'SilentlyContinue'$\r$\n"
  FileWrite $2 "$$proc = Get-CimInstance Win32_Process -Filter $\"Name='myl4uncher.exe'$\" | Where-Object { $$_.ExecutablePath } | Select-Object -First 1$\r$\n"
  FileWrite $2 "if ($$proc -and $$proc.ExecutablePath) {$\r$\n"
  FileWrite $2 "  $$dir = Split-Path -Parent $$proc.ExecutablePath$\r$\n"
  FileWrite $2 "  if ($$dir -and (Test-Path -LiteralPath $$dir)) { [IO.File]::WriteAllText($$env:MYL4_ORIG_DIR_OUT, $$dir.Trim(), [Text.UTF8Encoding]::new($$false)) }$\r$\n"
  FileWrite $2 "}$\r$\n"
  FileClose $2
  Delete "$PLUGINSDIR\orig-dir.txt"
  System::Call 'Kernel32::SetEnvironmentVariable(t "MYL4_ORIG_DIR_OUT", t "$PLUGINSDIR\orig-dir.txt")'
  nsExec::ExecToLog '"$1" -NoProfile -NonInteractive -WindowStyle Hidden -ExecutionPolicy Bypass -File "$PLUGINSDIR\detect-orig-dir.ps1"'
  Pop $0
  IfFileExists "$PLUGINSDIR\orig-dir.txt" 0 myl4_after_dir_detect
  FileOpen $2 "$PLUGINSDIR\orig-dir.txt" r
  FileRead $2 $0
  FileClose $2
  StrCmp $0 "" myl4_after_dir_detect
  StrCpy $INSTDIR $0

  myl4_after_dir_detect:
  FileOpen $2 "$PLUGINSDIR\pre-stop-app.ps1" w
  FileWrite $2 "$$ErrorActionPreference = 'SilentlyContinue'$\r$\n"
  FileWrite $2 "Get-Process -Name 'myl4uncher' -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue$\r$\n"
  FileWrite $2 "Start-Sleep -Milliseconds 180$\r$\n"
  FileClose $2
  nsExec::ExecToLog '"$1" -NoProfile -NonInteractive -WindowStyle Hidden -ExecutionPolicy Bypass -File "$PLUGINSDIR\pre-stop-app.ps1"'
  Pop $0

  IfSilent 0 myl4_init_done
  IfFileExists "$INSTDIR\myl4uncher.exe" 0 myl4_init_done
  Delete "$INSTDIR\myl4uncher.exe.old"
  Rename "$INSTDIR\myl4uncher.exe" "$INSTDIR\myl4uncher.exe.old"

  myl4_init_done:
  Pop $2
  Pop $1
  Pop $0
!macroend

!macro customInstall
  Delete "$INSTDIR\myl4uncher.exe.old"
!macroend

!macro customUnInstallBefore
  Delete "$INSTDIR\myl4uncher.exe.old"
  nsExec::ExecToStack 'taskkill /F /IM myl4uncher.exe'
  Pop $R0
  Pop $R0
!macroend
