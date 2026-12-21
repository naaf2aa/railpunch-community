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
set "RP_option=Unknown option"
set "RP_user=LOCALAPPDATA unavailable. Use a regular account."
set "RP_source=Run install.cmd from the extracted package."
set "RP_missing=Missing file. Extract the entire package into an empty folder."
set "RP_bad=Verification failed. Download again and extract into an empty folder."
set "RP_stage=Cannot clear previous setup files. Close the server and retry."
set "RP_dest=Cannot remove incomplete installation."
set "RP_verify=Copied files failed verification. Existing installation unchanged."
set "RP_rename=Cannot rename the new version folder."
set "RP_damaged=Damaged installation. Close all servers, remove this version from versions and reinstall."
set "RP_current=Cannot update current.txt."
set "RP_done=Installed"
set "RP_auto=Installed. Automatic startup setup failed. Retry with autostart.cmd."
set "RP_dir=Cannot open installation folder. Check permissions and path."
set "RP_copy=Copy failed. Check free space and permissions. Existing installation unchanged."
if "%RP_LANG%"=="ko" (
  set "RP_option=알 수 없는 옵션"
  set "RP_user=LOCALAPPDATA를 찾을 수 없습니다. 일반 사용자 계정으로 실행하세요."
  set "RP_source=압축을 푼 폴더에서 install.cmd를 실행하세요."
  set "RP_missing=파일이 없습니다. 빈 폴더에 모두 다시 풀어 주세요."
  set "RP_bad=파일 확인 실패. 다시 받아 빈 폴더에 풀어 주세요."
  set "RP_stage=이전 설치 임시 파일을 지울 수 없습니다. 서버를 닫고 다시 실행하세요."
  set "RP_dest=미완료 설치 폴더를 지울 수 없습니다."
  set "RP_verify=복사한 파일 확인 실패. 기존 설치는 그대로입니다."
  set "RP_rename=새 버전 폴더 이름을 바꾸지 못했습니다."
  set "RP_damaged=설치본이 손상됐습니다. 서버를 모두 닫고 versions에서 해당 버전 폴더를 지운 뒤 다시 설치하세요."
  set "RP_current=current.txt를 바꾸지 못했습니다."
  set "RP_done=설치 완료"
  set "RP_auto=설치는 완료됐지만 자동 시작 설정에 실패했습니다. autostart.cmd로 다시 시도하세요."
  set "RP_dir=설치 폴더를 열 수 없습니다. 권한과 경로를 확인하세요."
  set "RP_copy=복사 실패. 공간과 권한을 확인하세요. 기존 설치는 그대로입니다."
)
if "%RP_LANG%"=="ja" (
  set "RP_option=不明なオプション"
  set "RP_user=LOCALAPPDATA がありません。一般アカウントで実行してください。"
  set "RP_source=展開したフォルダーの install.cmd を実行してください。"
  set "RP_missing=ファイルがありません。空のフォルダーにすべて展開してください。"
  set "RP_bad=検証に失敗しました。再度ダウンロードして空のフォルダーに展開してください。"
  set "RP_stage=一時ファイルを削除できません。サーバーを閉じて再試行してください。"
  set "RP_dest=未完了のインストールを削除できません。"
  set "RP_verify=コピーの検証に失敗しました。既存のインストールは変更していません。"
  set "RP_rename=新版のフォルダー名を変更できません。"
  set "RP_damaged=破損しています。全サーバーを閉じて versions 内の該当バージョンを削除し、再インストールしてください。"
  set "RP_current=current.txt を更新できません。"
  set "RP_done=インストール完了"
  set "RP_auto=インストール完了。自動起動の設定に失敗しました。autostart.cmd で再試行してください。"
  set "RP_dir=インストール先を開けません。権限とパスを確認してください。"
  set "RP_copy=コピーに失敗しました。空き容量と権限を確認してください。既存のインストールは保持しています。"
)
if "%RP_LANG%"=="es" (
  set "RP_option=Opción desconocida"
  set "RP_user=Falta LOCALAPPDATA. Usa una cuenta estándar."
  set "RP_source=Ejecuta install.cmd en la carpeta extraída."
  set "RP_missing=Falta un archivo. Extrae todo en una carpeta vacía."
  set "RP_bad=Falló la verificación. Descarga de nuevo y extrae en una carpeta vacía."
  set "RP_stage=No se pueden borrar los temporales. Cierra el servidor y reintenta."
  set "RP_dest=No se puede eliminar la instalación incompleta."
  set "RP_verify=Falló la verificación de la copia. Se conserva la instalación actual."
  set "RP_rename=No se puede renombrar la carpeta de la nueva versión."
  set "RP_damaged=Instalación dañada. Cierra los servidores, elimina esta versión de versions y reinstala."
  set "RP_current=No se puede actualizar current.txt."
  set "RP_done=Instalado"
  set "RP_auto=Instalación completa. Falló el inicio automático. Reintenta con autostart.cmd."
  set "RP_dir=No se puede abrir la carpeta de instalación. Revisa los permisos y la ruta."
  set "RP_copy=Error al copiar. Revisa el espacio y los permisos. Se conserva la instalación actual."
)
if "%RP_LANG%"=="fr" (
  set "RP_option=Option inconnue"
  set "RP_user=LOCALAPPDATA introuvable. Utilisez un compte standard."
  set "RP_source=Exécutez install.cmd depuis le dossier extrait."
  set "RP_missing=Fichier manquant. Extrayez tout dans un dossier vide."
  set "RP_bad=Échec de la vérification. Téléchargez à nouveau et extrayez dans un dossier vide."
  set "RP_stage=Impossible de supprimer les fichiers temporaires. Fermez le serveur et réessayez."
  set "RP_dest=Impossible de supprimer l’installation incomplète."
  set "RP_verify=Échec de la vérification de la copie. Installation actuelle conservée."
  set "RP_rename=Impossible de renommer le dossier de la nouvelle version."
  set "RP_damaged=Installation endommagée. Fermez les serveurs, supprimez cette version dans versions et réinstallez."
  set "RP_current=Impossible de mettre à jour current.txt."
  set "RP_done=Installation terminée"
  set "RP_auto=Installation terminée. Échec du démarrage automatique. Réessayez avec autostart.cmd."
  set "RP_dir=Impossible d’ouvrir le dossier d’installation. Vérifiez les droits et le chemin."
  set "RP_copy=Échec de la copie. Vérifiez l’espace et les droits. Installation actuelle conservée."
)
if "%RP_LANG%"=="zh-Hans" (
  set "RP_option=未知选项"
  set "RP_user=找不到 LOCALAPPDATA。请使用普通账户。"
  set "RP_source=请在解压后的文件夹中运行 install.cmd。"
  set "RP_missing=文件缺失。请全部解压到空文件夹。"
  set "RP_bad=文件校验失败。请重新下载并解压到空文件夹。"
  set "RP_stage=无法清除临时文件。请关闭服务器后重试。"
  set "RP_dest=无法移除未完成的安装。"
  set "RP_verify=副本校验失败。原有安装未更改。"
  set "RP_rename=无法重命名新版本文件夹。"
  set "RP_damaged=安装已损坏。请关闭所有服务器，删除 versions 下对应的版本文件夹后重新安装。"
  set "RP_current=无法更新 current.txt。"
  set "RP_done=安装完成"
  set "RP_auto=安装完成。自动启动设置失败。请运行 autostart.cmd 重试。"
  set "RP_dir=无法打开安装文件夹。请检查权限和路径。"
  set "RP_copy=复制失败。请检查可用空间和权限。原有安装未更改。"
)
if "%RP_LANG%"=="zh-Hant" (
  set "RP_option=未知選項"
  set "RP_user=找不到 LOCALAPPDATA。請使用一般帳號。"
  set "RP_source=請在解壓縮後的資料夾中執行 install.cmd。"
  set "RP_missing=缺少檔案。請全部解壓縮到空資料夾。"
  set "RP_bad=檔案驗證失敗。請重新下載並解壓縮到空資料夾。"
  set "RP_stage=無法清除暫存檔。請關閉伺服器後重試。"
  set "RP_dest=無法移除未完成的安裝。"
  set "RP_verify=副本驗證失敗。原有安裝未變更。"
  set "RP_rename=無法重新命名新版本資料夾。"
  set "RP_damaged=安裝已損壞。請關閉所有伺服器，刪除 versions 下對應的版本資料夾後重新安裝。"
  set "RP_current=無法更新 current.txt。"
  set "RP_done=安裝完成"
  set "RP_auto=安裝完成。自動啟動設定失敗。請執行 autostart.cmd 重試。"
  set "RP_dir=無法開啟安裝資料夾。請檢查權限和路徑。"
  set "RP_copy=複製失敗。請檢查可用空間和權限。原有安裝未變更。"
)
rem 원래 코드 페이지를 끝날 때 되돌린다(start-host.cmd :quit와 같은 이유)
set "RC=1"
cd /d "%~dp0"
rem 사용: install.cmd, 옵션은 --install-only, --autostart, --no-autostart (일반 사용자 권한)
set "VER=BUILD_ID"
set "EXE_SHA=EXE_SHA256_ID"
set "MAN_SHA=MANIFEST_SHA256_ID"
set "ONLY="
set "AUTO="
set "STAGE="
set "MSG="
:args
if "%~1"=="" goto argsdone
if /i "%~1"=="--install-only" (set "ONLY=1") else if /i "%~1"=="--autostart" (set "AUTO=on") else if /i "%~1"=="--no-autostart" (set "AUTO=off") else (set "MSG=%RP_option%: %~1" & goto fail)
shift
goto args
:argsdone
if not defined LOCALAPPDATA (set "MSG=%RP_user%" & goto fail)
echo %VER%| findstr /r /x "[0-9a-f][0-9a-f]*" >nul || (set "MSG=%RP_source%" & goto fail)
if not exist railpunch.exe (set "MSG=%RP_missing% railpunch.exe" & goto fail)
if not exist manifest.txt (set "MSG=%RP_missing% manifest.txt" & goto fail)
set "BASE=%LOCALAPPDATA%\RailpunchPreview"
set "VDIR=%BASE%\versions"
set "DEST=%VDIR%\%VER%"
set "STAGE=%VDIR%\%VER%.tmp"
set "SRC=%CD%"

rem 1. 풀린 파일 확인: 아무것도 바꾸기 전에 한다
call :hash "%CD%\manifest.txt"
if /i not "%H%"=="%MAN_SHA%" (set "MSG=%RP_bad%" & goto fail)
call :verify SRC
if errorlevel 1 (set "MSG=%RP_bad% %VBAD%" & goto fail)

if not exist "%BASE%\state" mkdir "%BASE%\state"
if not exist "%VDIR%" mkdir "%VDIR%"
if not exist "%BASE%\state" goto nodir
if not exist "%VDIR%" goto nodir

rem 2. 새 버전은 임시 폴더에 복사·확인한 뒤 이름만 바꿔 놓는다. 쓰는 중인 버전은 건드리지 않는다.
if exist "%STAGE%" rmdir /s /q "%STAGE%"
if exist "%STAGE%" (set "MSG=%RP_stage%" & goto fail)
if exist "%DEST%\ready" goto existing
if exist "%DEST%" rmdir /s /q "%DEST%"
if exist "%DEST%" (set "MSG=%RP_dest%" & goto fail)
mkdir "%STAGE%" || goto copyfail
copy /y railpunch.exe "%STAGE%\railpunch.exe" >nul || goto copyfail
copy /y manifest.txt "%STAGE%\manifest.txt" >nul || goto copyfail
xcopy /e /i /q /y web "%STAGE%\web" >nul || goto copyfail
call :verify STAGE
if errorlevel 1 (set "MSG=%RP_verify% %VBAD%" & goto fail)
if not exist "%STAGE%\web\index.html" (set "MSG=%RP_missing% web\index.html" & goto fail)
if not exist "%STAGE%\web\connect.html" (set "MSG=%RP_missing% web\connect.html" & goto fail)
>"%STAGE%\ready" echo %EXE_SHA%
ren "%STAGE%" "%VER%" || (set "MSG=%RP_rename%" & goto fail)
set "STAGE="
goto activate

:existing
rem 같은 버전이 이미 있어도 exe와 web 전체를 목록과 다시 대조한다(손상·변조 감지)
call :verify DEST
if errorlevel 1 (set "MSG=%RP_damaged% %VBAD%" & goto fail)

:activate
rem 3. 도우미 스크립트를 먼저 놓고 마지막에 current.txt만 바꾼다. 그 전에 실패하면 이전 설치가 그대로 쓰인다.
for %%f in (start-host.cmd approve.cmd autostart.cmd rollback.cmd) do call :put "%%f" || goto copyfail
cd /d "%BASE%" || goto nodir
rem 다음 실행에서 자동 복원이 수동 설치나 복귀를 뒤집지 않게 한다.
if exist ".updates\" (
  type nul >".updates\manual" || (set "MSG=%RP_current%" & goto fail)
)
set "OLD="
if exist current.txt for /f "delims=" %%i in ('findstr /r /x "[0-9a-f][0-9a-f]*" current.txt') do set "OLD=%%i"
if not defined OLD goto setcur
if /i "%OLD%"=="%VER%" goto setcur
if not exist "versions\%OLD%\ready" goto setcur
>previous.next echo %OLD%
move /y previous.next previous.txt >nul
:setcur
>current.next echo %VER%
move /y current.next current.txt >nul || (set "MSG=%RP_current%" & goto fail)
if exist "%DEST%\web\host-version.txt" type "%DEST%\web\host-version.txt"
echo %RP_done%: %VER%

if defined AUTO (
  call autostart.cmd %AUTO%
  if errorlevel 1 (set "MSG=%RP_auto%" & goto fail)
)
if defined ONLY (set "RC=0" & goto quit)
call start-host.cmd
set "RC=%errorlevel%"
goto quit

:nodir
set "MSG=%RP_dir%"
goto fail
:copyfail
set "MSG=%RP_copy%"
goto fail

:fail
setlocal EnableDelayedExpansion
>&2 echo !MSG!
endlocal
if defined STAGE if exist "%STAGE%" rmdir /s /q "%STAGE%" 2>nul
if not defined RP_NOPAUSE pause
set "RC=1"
:quit
if defined OLDCP if not "%OLDCP%"=="65001" chcp %OLDCP% >nul & exit /b %RC%
exit /b %RC%

:put
copy /y "%SRC%\%~1" "%BASE%\%~1" >nul
exit /b %errorlevel%

:hash
set "H="
for /f "skip=1 delims=" %%h in ('certutil -hashfile "%~1" SHA256 2^>nul') do if not defined H set "H=%%h"
if defined H set "H=%H: =%"
exit /b 0

:verify
rem %1은 확인할 폴더가 든 변수 이름(SRC, STAGE, DEST). 경로는 명령문에 넣지 않고 환경 변수로만 넘긴다.
rem PowerShell 한 번으로 manifest의 모든 SHA256을 확인한다. 상대 경로가 아니거나 폴더 밖을 가리키면 거절한다.
set "VBAD="
set "VOUT="
set "RP_VKEY=%~1"
for /f "usebackq delims=" %%v in (`powershell.exe -NoProfile -NonInteractive -Command "$ErrorActionPreference='Stop';$b='manifest.txt';try{$r=[IO.Path]::GetFullPath([Environment]::GetEnvironmentVariable($env:RP_VKEY)).TrimEnd('\')+'\';$a=[Security.Cryptography.SHA256]::Create();$n=0;foreach($l in [IO.File]::ReadAllLines($env:SRC+'\manifest.txt',[Text.Encoding]::UTF8)){if($l -eq ''){continue};$n++;$b='manifest.txt';if($l.IndexOf(' ') -ne 64){throw 'x'};$h=$l.Substring(0,64);$p=$l.Substring(65);$b=$p;if($h -notmatch '^[0-9a-f]{64}$'){throw 'x'};if($p -notmatch '^[^\\/:]+(\\[^\\/:]+)*$'){throw 'x'};foreach($g in $p.Split('\')){if($g.EndsWith('.') -or $g.EndsWith(' ')){throw 'x'}};$f=[IO.Path]::GetFullPath($r+$p);if(-not $f.StartsWith($r,[StringComparison]::OrdinalIgnoreCase)){throw 'x'};$fs=[IO.File]::OpenRead($f);try{$d=[BitConverter]::ToString($a.ComputeHash($fs)).Replace('-','')}finally{$fs.Dispose()};if($d -ne $h){throw 'x'}};if($n -lt 1){$b='manifest.txt';throw 'x'};'VERIFY:OK'}catch{$b -replace '[^A-Za-z0-9._\\-]','?'}"`) do if not defined VOUT set "VOUT=%%v"
set "RP_VKEY="
if "%VOUT%"=="VERIFY:OK" exit /b 0
if not defined VOUT set "VOUT=PowerShell"
set "VBAD=%VOUT%"
exit /b 1
