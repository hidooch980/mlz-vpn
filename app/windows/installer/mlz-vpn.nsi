Unicode true
ManifestDPIAware true

; -----------------------------------------------------------------------------
; MLZ VPN Windows installer (NSIS 3.x)
; Per-machine install into Program Files (admin-only ACLs). The UAC-elevated
; TUN engine loads sing-box/xray from $INSTDIR\cores and verifies their
; embedded SHA-256, so a standard user process must not be able to replace
; those files. A legacy per-user install (%LOCALAPPDATA%\Programs\MLZ VPN) of
; the same account is removed on upgrade.
; -----------------------------------------------------------------------------
; Build with scripts/build_windows_installer.ps1, which supplies:
;   APP_VERSION   semantic version from app/pubspec.yaml (e.g. 1.0.0)
;   APP_BUILD     build number from app/pubspec.yaml (e.g. 100)
;   SOURCE_DIR    Flutter Windows Release directory
;   OUTPUT_FILE   destination setup .exe
;   APP_ICON      app icon .ico
;   LICENSE_FILE  project LICENSE
; -----------------------------------------------------------------------------

!ifndef APP_VERSION
  !error "APP_VERSION is required"
!endif
!ifndef APP_BUILD
  !define APP_BUILD "0"
!endif
!ifndef SOURCE_DIR
  !error "SOURCE_DIR is required"
!endif
!ifndef OUTPUT_FILE
  !error "OUTPUT_FILE is required"
!endif
!ifndef APP_ICON
  !define APP_ICON "..\runner\resources\app_icon.ico"
!endif
!ifndef LICENSE_FILE
  !define LICENSE_FILE "..\..\..\LICENSE"
!endif

!define APP_NAME "MLZ VPN"
!define APP_PUBLISHER "MLZ VPN"
!define APP_URL "https://github.com/hidooch980/mlz-vpn"
!define APP_EXE "mlz_vpn.exe"
!define APP_ENGINE "mlz-engine.exe"
!define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\MLZVPN"

Name "${APP_NAME} ${APP_VERSION}"
Caption "${APP_NAME} ${APP_VERSION} Setup"
OutFile "${OUTPUT_FILE}"
Icon "${APP_ICON}"
UninstallIcon "${APP_ICON}"
BrandingText "${APP_NAME} ${APP_VERSION}"
!define LEGACY_DIR_KEY "Software\${APP_NAME}"
InstallDir "$PROGRAMFILES64\${APP_NAME}"
InstallDirRegKey HKLM "Software\${APP_NAME}" "InstallDir"
RequestExecutionLevel admin
SetCompressor /SOLID lzma
SetCompressorDictSize 64

VIProductVersion "${APP_VERSION}.${APP_BUILD}"
VIAddVersionKey /LANG=0 "ProductName" "${APP_NAME}"
VIAddVersionKey /LANG=0 "CompanyName" "${APP_PUBLISHER}"
VIAddVersionKey /LANG=0 "FileDescription" "${APP_NAME} Setup"
VIAddVersionKey /LANG=0 "FileVersion" "${APP_VERSION}.${APP_BUILD}"
VIAddVersionKey /LANG=0 "ProductVersion" "${APP_VERSION}"
VIAddVersionKey /LANG=0 "LegalCopyright" "MIT License"

!include "MUI2.nsh"
!include "FileFunc.nsh"
!include "LogicLib.nsh"
!include "x64.nsh"

!define MUI_ABORTWARNING
!define MUI_ICON "${APP_ICON}"
!define MUI_UNICON "${APP_ICON}"
!define MUI_WELCOMEPAGE_TITLE "نصب ${APP_NAME}"
!define MUI_WELCOMEPAGE_TEXT "این برنامه نسخهٔ رایگان و متن‌باز ${APP_NAME} را برای همهٔ کاربران در Program Files نصب می‌کند (نیاز به دسترسی Administrator).$\r$\n$\r$\nاتصال TUN در زمان استفاده درخواست UAC می‌دهد؛ حالت پروکسی بدون UAC کار می‌کند."
!define MUI_FINISHPAGE_TITLE "${APP_NAME} نصب شد"
!define MUI_FINISHPAGE_TEXT "می‌توانید همین حالا برنامه را اجرا کنید. برای اتصال TUN، ویندوز درخواست UAC نمایش می‌دهد."
; The installer runs elevated; launch the app through Explorer so it starts
; with the user's normal (non-admin) token instead of inheriting elevation.
!define MUI_FINISHPAGE_RUN ""
!define MUI_FINISHPAGE_RUN_FUNCTION LaunchAppUnelevated
!define MUI_FINISHPAGE_RUN_TEXT "اجرای ${APP_NAME}"
!define MUI_FINISHPAGE_NOREBOOTSUPPORT

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "${LICENSE_FILE}"
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "Farsi"

Function .onInit
  ${If} ${RunningX64}
    SetRegView 64
  ${EndIf}
  UserInfo::GetAccountType
  Pop $0
  ${If} $0 != "admin"
    MessageBox MB_ICONSTOP "نصب ${APP_NAME} به دسترسی Administrator نیاز دارد."
    SetErrorLevel 740
    Quit
  ${EndIf}
FunctionEnd

Function un.onInit
  ${If} ${RunningX64}
    SetRegView 64
  ${EndIf}
FunctionEnd

Function LaunchAppUnelevated
  Exec '"$WINDIR\explorer.exe" "$INSTDIR\${APP_EXE}"'
FunctionEnd

; Remove a legacy per-user install of the current account (earlier
; installers used %LOCALAPPDATA%\Programs\MLZ VPN + HKCU). Only a directory
; that is named "MLZ VPN" and contains our uninstaller is deleted.
Function RemoveLegacyPerUserInstall
  ; $LOCALAPPDATA/$SMPROGRAMS/$DESKTOP must refer to the user's own folders.
  SetShellVarContext current
  ReadRegStr $0 HKCU "${LEGACY_DIR_KEY}" "InstallDir"
  ${If} $0 == ""
    StrCpy $0 "$LOCALAPPDATA\Programs\${APP_NAME}"
  ${EndIf}
  ${If} $0 == $INSTDIR
    SetShellVarContext all
    Return
  ${EndIf}
  ${GetFileName} "$0" $1
  ${If} $1 == "${APP_NAME}"
  ${AndIf} ${FileExists} "$0\Uninstall.exe"
    DetailPrint "Removing legacy per-user install: $0"
    RMDir /r "$0"
  ${EndIf}
  Delete "$SMPROGRAMS\${APP_NAME}\${APP_NAME}.lnk"
  Delete "$SMPROGRAMS\${APP_NAME}\Uninstall ${APP_NAME}.lnk"
  RMDir "$SMPROGRAMS\${APP_NAME}"
  Delete "$DESKTOP\${APP_NAME}.lnk"
  DeleteRegKey HKCU "${UNINST_KEY}"
  DeleteRegKey HKCU "${LEGACY_DIR_KEY}"
  SetShellVarContext all
FunctionEnd

Section "برنامهٔ اصلی (الزامی)" SEC_MAIN
  SectionIn RO
  SetShellVarContext all

  ; Stop an old build before replacing its executables. Ignore failures when
  ; the app is not running.
  nsExec::ExecToLog "taskkill /F /IM ${APP_EXE}"
  nsExec::ExecToLog "taskkill /F /IM ${APP_ENGINE}"
  Sleep 500

  Call RemoveLegacyPerUserInstall

  ; Never reuse generated configs or downloaded installers across versions.
  RMDir /r "$INSTDIR\runtime"

  SetOutPath "$INSTDIR"
  File /r "${SOURCE_DIR}\\*"

  ; Explicitly protect executable cores and active-version state. SYSTEM and
  ; Administrators may modify them; standard users receive read/execute only.
  CreateDirectory "$INSTDIR\\cores"
  CreateDirectory "$INSTDIR\\active"
  ExecWait '"$SYSDIR\\icacls.exe" "$INSTDIR\\cores" /inheritance:r /grant:r "*S-1-5-18:(OI)(CI)F" "*S-1-5-32-544:(OI)(CI)F" "*S-1-5-32-545:(OI)(CI)RX" /T /C' $0
  ${If} $0 != 0
    MessageBox MB_ICONSTOP "اعمال مجوزهای امنیتی پوشهٔ هسته‌ها ناموفق بود (کد $0). نصب متوقف شد."
    Abort
  ${EndIf}
  ExecWait '"$SYSDIR\\icacls.exe" "$INSTDIR\\active" /inheritance:r /grant:r "*S-1-5-18:(OI)(CI)F" "*S-1-5-32-544:(OI)(CI)F" "*S-1-5-32-545:(OI)(CI)RX" /T /C' $0
  ${If} $0 != 0
    MessageBox MB_ICONSTOP "اعمال مجوزهای امنیتی پوشهٔ وضعیت هسته‌ها ناموفق بود (کد $0). نصب متوقف شد."
    Abort
  ${EndIf}
  WriteUninstaller "$INSTDIR\Uninstall.exe"

  CreateDirectory "$SMPROGRAMS\${APP_NAME}"
  CreateShortcut "$SMPROGRAMS\${APP_NAME}\${APP_NAME}.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_EXE}" 0 SW_SHOWNORMAL "" "${APP_NAME}"
  CreateShortcut "$SMPROGRAMS\${APP_NAME}\Uninstall ${APP_NAME}.lnk" "$INSTDIR\Uninstall.exe"

  WriteRegStr HKLM "Software\${APP_NAME}" "InstallDir" "$INSTDIR"
  WriteRegStr HKLM "${UNINST_KEY}" "DisplayName" "${APP_NAME}"
  WriteRegStr HKLM "${UNINST_KEY}" "DisplayVersion" "${APP_VERSION}"
  WriteRegStr HKLM "${UNINST_KEY}" "Publisher" "${APP_PUBLISHER}"
  WriteRegStr HKLM "${UNINST_KEY}" "URLInfoAbout" "${APP_URL}"
  WriteRegStr HKLM "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKLM "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\${APP_EXE},0"
  WriteRegStr HKLM "${UNINST_KEY}" "UninstallString" "$\"$INSTDIR\Uninstall.exe$\""
  WriteRegStr HKLM "${UNINST_KEY}" "QuietUninstallString" "$\"$INSTDIR\Uninstall.exe$\" /S"
  WriteRegDWORD HKLM "${UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKLM "${UNINST_KEY}" "NoRepair" 1
SectionEnd

Section /o "میان‌بر روی دسکتاپ" SEC_DESKTOP
  SetShellVarContext all
  CreateShortcut "$DESKTOP\${APP_NAME}.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_EXE}" 0 SW_SHOWNORMAL "" "${APP_NAME}"
SectionEnd

Section "Uninstall"
  SetShellVarContext all
  nsExec::ExecToLog "taskkill /F /IM ${APP_EXE}"
  nsExec::ExecToLog "taskkill /F /IM ${APP_ENGINE}"
  Sleep 500

  Delete "$SMPROGRAMS\${APP_NAME}\${APP_NAME}.lnk"
  Delete "$SMPROGRAMS\${APP_NAME}\Uninstall ${APP_NAME}.lnk"
  RMDir "$SMPROGRAMS\${APP_NAME}"
  Delete "$DESKTOP\${APP_NAME}.lnk"

  DeleteRegKey HKLM "${UNINST_KEY}"
  DeleteRegKey HKLM "Software\${APP_NAME}"

  RMDir /r "$INSTDIR"
SectionEnd
