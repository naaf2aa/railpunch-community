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
set "RP_none=No previous version."
set "RP_folder=Previous version folder missing"
set "RP_current=Cannot update current.txt."
set "RP_restored=Restored previous version"
set "RP_restart=If you closed the server, run start-host.cmd."
if "%RP_LANG%"=="ko" (
  set "RP_none=되돌릴 이전 버전이 없습니다."
  set "RP_folder=이전 버전 폴더가 없습니다"
  set "RP_current=current.txt를 바꾸지 못했습니다."
  set "RP_restored=이전 버전으로 되돌렸습니다"
  set "RP_restart=서버 창을 닫았다면 start-host.cmd로 다시 시작하세요."
)
if "%RP_LANG%"=="ja" (
  set "RP_none=以前のバージョンがありません。"
  set "RP_folder=以前のバージョンのフォルダーがありません"
  set "RP_current=current.txt を更新できません。"
  set "RP_restored=以前のバージョンに戻しました"
  set "RP_restart=サーバーを閉じた場合は start-host.cmd を実行してください。"
)
if "%RP_LANG%"=="es" (
  set "RP_none=No hay una versión anterior."
  set "RP_folder=Falta la carpeta de la versión anterior"
  set "RP_current=No se puede actualizar current.txt."
  set "RP_restored=Se restauró la versión anterior"
  set "RP_restart=Si cerraste el servidor, ejecuta start-host.cmd."
)
if "%RP_LANG%"=="fr" (
  set "RP_none=Aucune version précédente."
  set "RP_folder=Dossier de la version précédente introuvable"
  set "RP_current=Impossible de mettre à jour current.txt."
  set "RP_restored=Version précédente restaurée"
  set "RP_restart=Si vous avez fermé le serveur, lancez start-host.cmd."
)
if "%RP_LANG%"=="zh-Hans" (
  set "RP_none=没有旧版本。"
  set "RP_folder=找不到旧版本文件夹"
  set "RP_current=无法更新 current.txt。"
  set "RP_restored=已恢复旧版本"
  set "RP_restart=如果已关闭服务器，请运行 start-host.cmd。"
)
if "%RP_LANG%"=="zh-Hant" (
  set "RP_none=沒有舊版本。"
  set "RP_folder=找不到舊版本資料夾"
  set "RP_current=無法更新 current.txt。"
  set "RP_restored=已還原舊版本"
  set "RP_restart=如果已關閉伺服器，請執行 start-host.cmd。"
)
rem 원래 코드 페이지를 끝날 때 되돌린다(start-host.cmd :quit와 같은 이유)
set "RC=1"
cd /d "%~dp0"
rem 현재 버전과 직전 버전을 맞바꾼다. 실행 중인 서버 창은 먼저 닫고(세션은 Railpunch에서 종료) 실행한다.
set "CUR="
set "PREV="
if exist current.txt for /f "delims=" %%i in ('findstr /r /x "[0-9a-f][0-9a-f]*" current.txt') do set "CUR=%%i"
if exist previous.txt for /f "delims=" %%i in ('findstr /r /x "[0-9a-f][0-9a-f]*" previous.txt') do set "PREV=%%i"
if not defined PREV (>&2 echo %RP_none% & set "RC=1" & goto quit)
if not exist "versions\%PREV%\ready" (>&2 echo %RP_folder%: %PREV% & set "RC=1" & goto quit)
rem 다음 실행에서 자동 복원이 수동 설치나 복귀를 뒤집지 않게 한다.
if exist ".updates\" (
  type nul >".updates\manual" || (>&2 echo %RP_current% & goto quit)
)
>current.next echo %PREV%
move /y current.next current.txt >nul || (>&2 echo %RP_current% & set "RC=1" & goto quit)
if defined CUR (
  >previous.next echo %CUR%
  move /y previous.next previous.txt >nul
)
echo %RP_restored%: %PREV%
echo %RP_restart%
set "RC=0"
:quit
if defined OLDCP if not "%OLDCP%"=="65001" chcp %OLDCP% >nul & exit /b %RC%
exit /b %RC%
