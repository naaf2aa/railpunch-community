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
set "RP_fallback=Current version unavailable. Starting previous version."
set "RP_missing=No usable version. Run install.cmd from a fresh download."
set "RP_down=Server did not start. Check its window for errors or run rollback.cmd to restore the previous version."
set "RP_timeout=Server not listening after 12 s. Run start-host.cmd to check errors."
set "RP_failed=Cannot start railpunch.exe"
if "%RP_LANG%"=="ko" (
  set "RP_fallback=현재 버전을 열 수 없어 이전 버전으로 시작합니다."
  set "RP_missing=시작할 수 있는 버전이 없습니다. 새 압축 파일의 install.cmd를 실행하세요."
  set "RP_down=서버 창의 오류를 확인하세요. 이전 버전으로 되돌리려면 rollback.cmd를 실행하세요."
  set "RP_timeout=12초 안에 서버 응답 없음. start-host.cmd를 실행해 오류 확인."
  set "RP_failed=railpunch.exe 실행 실패"
)
if "%RP_LANG%"=="ja" (
  set "RP_fallback=現在のバージョンを開けないため旧版を起動します。"
  set "RP_missing=起動できるバージョンがありません。再入手して install.cmd を実行してください。"
  set "RP_down=サーバー画面でエラーを確認してください。旧版に戻すには rollback.cmd を実行してください。"
  set "RP_timeout=12 秒以内に応答なし。start-host.cmd でエラーを確認してください。"
  set "RP_failed=railpunch.exe を起動できません"
)
if "%RP_LANG%"=="es" (
  set "RP_fallback=Versión actual no disponible. Se iniciará la anterior."
  set "RP_missing=No hay versiones disponibles. Descarga otra copia y ejecuta install.cmd."
  set "RP_down=Revisa el error en la ventana del servidor o ejecuta rollback.cmd para volver a la versión anterior."
  set "RP_timeout=Sin respuesta en 12 s. Ejecuta start-host.cmd para ver los errores."
  set "RP_failed=No se puede iniciar railpunch.exe"
)
if "%RP_LANG%"=="fr" (
  set "RP_fallback=Version actuelle indisponible. Démarrage de la version précédente."
  set "RP_missing=Aucune version disponible. Téléchargez à nouveau et exécutez install.cmd."
  set "RP_down=Vérifiez l’erreur dans la fenêtre du serveur ou lancez rollback.cmd pour revenir à la version précédente."
  set "RP_timeout=Aucune réponse après 12 s. Lancez start-host.cmd pour voir les erreurs."
  set "RP_failed=Impossible de lancer railpunch.exe"
)
if "%RP_LANG%"=="zh-Hans" (
  set "RP_fallback=当前版本不可用。正在启动旧版本。"
  set "RP_missing=没有可用版本。请重新下载并运行 install.cmd。"
  set "RP_down=请检查服务器窗口中的错误，或运行 rollback.cmd 恢复旧版本。"
  set "RP_timeout=服务器 12 秒内未响应。请运行 start-host.cmd 查看错误。"
  set "RP_failed=无法启动 railpunch.exe"
)
if "%RP_LANG%"=="zh-Hant" (
  set "RP_fallback=目前版本無法使用。正在啟動舊版本。"
  set "RP_missing=沒有可用版本。請重新下載並執行 install.cmd。"
  set "RP_down=請檢查伺服器視窗中的錯誤，或執行 rollback.cmd 還原舊版本。"
  set "RP_timeout=伺服器 12 秒內未回應。請執行 start-host.cmd 查看錯誤。"
  set "RP_failed=無法啟動 railpunch.exe"
)
rem chcp는 콘솔 전체 설정이라 setlocal이 되돌리지 않는다. 같은 콘솔의 부모(PowerShell 등)가 65001을 물려받으면
rem 이어서 파이프로 넘기는 입력에 BOM이 붙을 수 있어, 원래 코드 페이지를 기억했다가 끝날 때 되돌린다(:quit).
rem 위 줄들은 원래 코드 페이지로 읽히므로 ASCII만 쓴다.
cd /d "%~dp0"
rem 사용: start-host.cmd [--login]  (--login: 로그인 때 자동 시작용, 승인 없이 서버만 최소화 창으로 켜고 실패는 start-host.log에 남긴다)
set "LOGIN="
if /i "%~1"=="--login" set "LOGIN=1"
call :pick current.txt
if not defined HOST (
  call :pick previous.txt
  if defined HOST echo %RP_fallback%
)
if not defined HOST (
  >&2 echo %RP_missing%
  if not defined LOGIN pause
  set "RC=1"
  goto quit
)
call :listening && goto ready
rem 경로는 환경 변수로 넘긴다(공백, 괄호, & 가 든 경로도 따옴표 안에서만 펼쳐지게)
set "RP_EXE=%HOST%\railpunch.exe"
set "RP_STATE=%~dp0state"
set "RP_WEB=%HOST%\web"
if defined LOGIN goto spawnlogin
rem 대화형: 서버가 바로 끝나도 오류가 보이도록 창을 cmd /k로 남긴다
start "Railpunch Preview" cmd /k ""%%RP_EXE%%" -host-preview -addr 127.0.0.1:14317 -origin http://127.0.0.1:14317 -state "%%RP_STATE%%" -web "%%RP_WEB%%""
goto spawned
:spawnlogin
rem 로그인용: start는 부모의 상속 가능 핸들(출력 리다이렉션 파이프 포함)을 서버에 넘겨 부모가 출력 끝을 못 받고 멈춘다.
rem Start-Process(ShellExecute)는 핸들을 상속하지 않는다.
"%SystemRoot%\System32\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -Command "$q=[char]34; $a='-host-preview -addr 127.0.0.1:14317 -origin http://127.0.0.1:14317 -state '+$q+$env:RP_STATE+$q+' -web '+$q+$env:RP_WEB+$q; try { Start-Process -FilePath $env:RP_EXE -ArgumentList $a -WindowStyle Minimized -ErrorAction Stop } catch { exit 1 }" <nul >nul 2>nul
if errorlevel 1 goto spawnfail
:spawned
set /a N=0
:wait
call :listening && goto ready
set /a N+=1
if %N% GEQ 12 goto down
ping -n 2 127.0.0.1 >nul
goto wait
:down
>&2 echo %RP_down%
if defined LOGIN call :log "%VER% %RP_timeout%"
if not defined LOGIN pause
set "RC=1"
goto quit
:spawnfail
>&2 echo %RP_failed% %VER%
call :log "%VER% %RP_failed%"
set "RC=1"
goto quit
:ready
set "RC=0"
if defined LOGIN goto quit
start "" http://127.0.0.1:14317/connect.html
call "%~dp0approve.cmd"
goto quit

rem 복원과 끝냄을 한 줄에 둬 chcp 뒤 UTF-8 글을 다시 해석하지 않는다. 기억한 값이 없거나 이미 65001이면 그대로 둔다.
:quit
if defined OLDCP if not "%OLDCP%"=="65001" chcp %OLDCP% >nul & exit /b %RC%
exit /b %RC%

:log
rem 메시지는 지연 확장으로 출력해 &, 괄호, ^ 가 든 글도 명령으로 해석되지 않게 한다
setlocal EnableDelayedExpansion
set "LOGMSG=%~1"
>>"%~dp0start-host.log" echo %date% %time% !LOGMSG!
endlocal
exit /b 0

:listening
netstat -ano | findstr /r /c:"127\.0\.0\.1:14317 .*LISTENING" >nul
exit /b %errorlevel%

:pick
set "HOST="
set "VER="
if not exist "%~1" exit /b 0
for /f "delims=" %%i in ('findstr /r /x "[0-9a-f][0-9a-f]*" "%~1"') do set "VER=%%i"
if not defined VER exit /b 0
set "D=%~dp0versions\%VER%"
if not exist "%D%\ready" exit /b 0
set "WANT="
set /p WANT=<"%D%\ready"
set "H="
for /f "skip=1 delims=" %%h in ('certutil -hashfile "%D%\railpunch.exe" SHA256 2^>nul') do if not defined H set "H=%%h"
if not defined H exit /b 0
set "H=%H: =%"
rem 예전 설치기가 남긴 ready(ok)는 해시 비교 없이 받아들인다
if /i "%WANT%"=="ok" set "WANT=%H%"
if /i not "%H%"=="%WANT%" exit /b 0
set "HOST=%D%"
exit /b 0
