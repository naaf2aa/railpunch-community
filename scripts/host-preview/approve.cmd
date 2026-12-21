@echo off
setlocal DisableDelayedExpansion
set "OLDCP="
for /f "tokens=2 delims=:." %%c in ('chcp') do set /a "OLDCP=%%c" >nul 2>nul
if "%OLDCP%"=="0" set "OLDCP="
chcp 65001 >nul
rem Windows UI 언어를 사용한다. 명령줄에 환경 변수 값을 직접 펼치지 않는다.
set "RP_LANG=en"
for /f "delims=" %%l in ('powershell.exe -NoProfile -NonInteractive -Command "$l=$env:RAILPUNCH_LANG; if (-not $l) {$l=[Globalization.CultureInfo]::CurrentUICulture.Name}; if ($l -match '^zh[-_](Hant|TW|HK|MO)') {'zh-Hant'} elseif ($l -match '^zh') {'zh-Hans'} elseif ($l -match '^(ko|ja|es|fr)') {$Matches[1].ToLowerInvariant()} else {'en'}" 2^>nul') do set "RP_LANG=%%l"
set "RAILPUNCH_LANG=%RP_LANG%"
set "RP_install=Run install.cmd first."
set "RP_missing=Installed version not found."
if "%RP_LANG%"=="ko" (
  set "RP_install=install.cmd를 먼저 실행하세요."
  set "RP_missing=설치된 버전을 찾을 수 없습니다."
)
if "%RP_LANG%"=="ja" (
  set "RP_install=先に install.cmd を実行してください。"
  set "RP_missing=インストール済みのバージョンが見つかりません。"
)
if "%RP_LANG%"=="es" (
  set "RP_install=Ejecuta primero install.cmd."
  set "RP_missing=No se encontró la versión instalada."
)
if "%RP_LANG%"=="fr" (
  set "RP_install=Exécutez d’abord install.cmd."
  set "RP_missing=Version installée introuvable."
)
if "%RP_LANG%"=="zh-Hans" (
  set "RP_install=请先运行 install.cmd。"
  set "RP_missing=找不到已安装的版本。"
)
if "%RP_LANG%"=="zh-Hant" (
  set "RP_install=請先執行 install.cmd。"
  set "RP_missing=找不到已安裝的版本。"
)
rem 원래 코드 페이지를 끝날 때 되돌린다(start-host.cmd :quit와 같은 이유)
set "RC=1"
cd /d "%~dp0"
set "VER="
if exist current.txt for /f "delims=" %%i in ('findstr /r /x "[0-9a-f][0-9a-f]*" current.txt') do set "VER=%%i"
if not defined VER (>&2 echo %RP_install% & pause & goto quit)
if not exist "%~dp0versions\%VER%\railpunch.exe" (>&2 echo %RP_missing% & pause & goto quit)
"%~dp0versions\%VER%\railpunch.exe" -state "%~dp0state" -approve-browser
set "RC=%errorlevel%"
pause
:quit
if defined OLDCP if not "%OLDCP%"=="65001" chcp %OLDCP% >nul & exit /b %RC%
exit /b %RC%
