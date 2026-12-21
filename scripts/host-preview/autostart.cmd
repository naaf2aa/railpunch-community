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
set "RP_folder=Run autostart.cmd in the installation folder."
set "RP_enable=Cannot enable automatic startup."
set "RP_on=Automatic startup enabled."
set "RP_off=Automatic startup disabled."
set "RP_disable=Cannot disable automatic startup."
set "RP_running=Running server unaffected."
if "%RP_LANG%"=="ko" (
  set "RP_folder=설치 폴더의 autostart.cmd로 실행하세요."
  set "RP_enable=자동 시작을 켜지 못했습니다."
  set "RP_on=자동 시작 켜짐"
  set "RP_off=자동 시작 꺼짐"
  set "RP_disable=자동 시작을 끄지 못했습니다."
  set "RP_running=실행 중인 서버는 그대로입니다."
)
if "%RP_LANG%"=="ja" (
  set "RP_folder=インストール先の autostart.cmd を実行してください。"
  set "RP_enable=自動起動を有効にできません。"
  set "RP_on=自動起動が有効です。"
  set "RP_off=自動起動が無効です。"
  set "RP_disable=自動起動を無効にできません。"
  set "RP_running=実行中のサーバーには影響しません。"
)
if "%RP_LANG%"=="es" (
  set "RP_folder=Ejecuta autostart.cmd en la carpeta de instalación."
  set "RP_enable=No se pudo activar el inicio automático."
  set "RP_on=Inicio automático activado."
  set "RP_off=Inicio automático desactivado."
  set "RP_disable=No se pudo desactivar el inicio automático."
  set "RP_running=No afecta al servidor en ejecución."
)
if "%RP_LANG%"=="fr" (
  set "RP_folder=Lancez autostart.cmd dans le dossier d’installation."
  set "RP_enable=Activation du démarrage automatique impossible."
  set "RP_on=Démarrage automatique activé."
  set "RP_off=Démarrage automatique désactivé."
  set "RP_disable=Désactivation du démarrage automatique impossible."
  set "RP_running=Le serveur en cours reste actif."
)
if "%RP_LANG%"=="zh-Hans" (
  set "RP_folder=请在安装文件夹中运行 autostart.cmd。"
  set "RP_enable=无法开启自动启动。"
  set "RP_on=已开启自动启动。"
  set "RP_off=已关闭自动启动。"
  set "RP_disable=无法关闭自动启动。"
  set "RP_running=不影响正在运行的服务器。"
)
if "%RP_LANG%"=="zh-Hant" (
  set "RP_folder=請在安裝資料夾中執行 autostart.cmd。"
  set "RP_enable=無法開啟自動啟動。"
  set "RP_on=已開啟自動啟動。"
  set "RP_off=已關閉自動啟動。"
  set "RP_disable=無法關閉自動啟動。"
  set "RP_running=不影響正在執行的伺服器。"
)
rem 원래 코드 페이지를 끝날 때 되돌린다(start-host.cmd :quit와 같은 이유)
set "RC=1"
rem 사용: autostart.cmd 뒤에 on, off, status 중 하나. 로그인할 때 서버를 조용히 시작할지 정한다(현재 사용자만, 관리자 권한 불필요).
set "KEY=HKCU\Software\Microsoft\Windows\CurrentVersion\Run"
set "NAME=RailpunchPreview"
if /i "%~1"=="on" goto on
if /i "%~1"=="off" goto off
if /i "%~1"=="status" goto status
echo autostart.cmd on ^| off ^| status
goto status
:on
if not exist "%~dp0current.txt" (>&2 echo %RP_folder% & set "RC=1" & goto quit)
reg add "%KEY%" /v %NAME% /t REG_SZ /d "\"%~dp0start-host.cmd\" --login" /f >nul || (>&2 echo %RP_enable% & set "RC=1" & goto quit)
echo %RP_on% autostart.cmd off
set "RC=0"
goto quit
:off
reg query "%KEY%" /v %NAME% >nul 2>&1 || (echo %RP_off% & set "RC=0" & goto quit)
reg delete "%KEY%" /v %NAME% /f >nul || (>&2 echo %RP_disable% & set "RC=1" & goto quit)
echo %RP_off% %RP_running%
set "RC=0"
goto quit
:status
reg query "%KEY%" /v %NAME% >nul 2>&1 && (echo %RP_on%) || (echo %RP_off%)
set "RC=0"
:quit
if defined OLDCP if not "%OLDCP%"=="65001" chcp %OLDCP% >nul & exit /b %RC%
exit /b %RC%
