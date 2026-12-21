#!/bin/sh
# 사용: ./install.sh [--autostart | --no-autostart | --rollback]
#  기본: 새로 설치하면 로그인 자동 시작을 켜고, 업데이트하면 기존 선택을 그대로 둔다.
#  --autostart / --no-autostart: 로그인(linger 허용 시 부팅) 때 자동 시작을 켜거나 끈다. 지금 실행은 계속된다.
#  --rollback: 직전 설치(railpunch.prev, web.prev)로 되돌린다.
set -eu
# RAILPUNCH_LANG이 지정되지 않으면 사용자 메시지 언어를 따른다.
rp_locale=${RAILPUNCH_LANG:-${LC_ALL:-${LC_MESSAGES:-${LANG:-en}}}}
case "$(printf '%s' "$rp_locale" | LC_ALL=C tr 'A-Z_' 'a-z-')" in
  ko*)
    rp_option='알 수 없는 옵션'
    rp_user='일반 사용자로 설치하세요.'
    rp_systemd='systemd 사용자 서비스를 쓸 수 있는 셸에 로그인해 다시 시도하세요. 아무것도 바꾸지 않았습니다.'
    rp_none='되돌릴 직전 설치가 없습니다.'
    rp_swap='직전 설치로 파일을 교체하지 못했습니다.'
    rp_retry='직전 버전이 시작되지 않아 되돌리기 전 버전을 다시 시작합니다.'
    rp_service='다시 시작하지 못했습니다. 로그 확인 명령'
    rp_restored='직전 설치로 되돌렸습니다.'
    rp_cpu='지원하지 않는 CPU입니다.'
    rp_arch='CPU에 맞는 묶음을 받으세요.'
    rp_sums='SHA256SUMS가 없습니다. 압축 파일을 빈 폴더에 다시 풀어 주세요.'
    rp_tool='파일 확인을 위해 sha256sum 또는 shasum을 설치하세요.'
    rp_bad='파일 확인에 실패했습니다. 다시 받아 빈 폴더에 풀어 주세요.'
    rp_web='web 폴더가 올바르지 않습니다.'
    rp_restore='설치에 실패해 이전 상태로 되돌립니다.'
    rp_files='파일 교체 중 실패했습니다. 기존 설치를 복원했습니다.'
    rp_start='새 버전이 시작되지 않았습니다. 기존 설치를 복원했습니다.'
    rp_enable='자동 시작을 켜지 못했습니다. 설치와 실행은 완료됐습니다.'
    rp_disable='자동 시작을 끄지 못했습니다. 설치와 실행은 완료됐습니다.'
    rp_on='로그인 때 자동 시작을 끄는 명령'
    rp_off='현재 실행 중입니다. 로그인 때 자동 시작을 켜는 명령'
    rp_rollback='직전 설치로 되돌리는 명령'
    rp_open='이 페이지를 열고 호스트에서 승인 명령을 실행하세요'
    rp_codex='다른 기능은 계속 쓸 수 있습니다. Codex 사용 전 확인 명령'
    ;;
  ja*)
    rp_option='不明なオプション'
    rp_user='一般ユーザーでインストールしてください。'
    rp_systemd='systemd ユーザーサービスを使えるシェルにログインして再試行してください。変更はありません。'
    rp_none='以前のバージョンがありません。'
    rp_swap='以前のファイルを復元できません。'
    rp_retry='旧版が起動しないため、現在のバージョンを再起動します。'
    rp_service='再起動できません。ログの確認コマンド'
    rp_restored='以前のバージョンに戻しました。'
    rp_cpu='未対応の CPU です。'
    rp_arch='この CPU 用のパッケージを入手してください。'
    rp_sums='SHA256SUMS がありません。空のフォルダーに再展開してください。'
    rp_tool='検証には sha256sum または shasum が必要です。'
    rp_bad='検証に失敗しました。再度ダウンロードして空のフォルダーに展開してください。'
    rp_web='web フォルダーが無効です。'
    rp_restore='インストールに失敗しました。変更を元に戻します。'
    rp_files='ファイルを置換できず、元に戻しました。'
    rp_start='新版が起動せず、変更を元に戻しました。'
    rp_enable='インストールして起動しましたが、自動起動を有効にできません。'
    rp_disable='インストールして起動しましたが、自動起動を無効にできません。'
    rp_on='ログイン時の自動起動をオフにするには'
    rp_off='実行中です。ログイン時の自動起動をオンにするには'
    rp_rollback='以前のバージョンに戻すには'
    rp_open='このページを開き、ホストで承認コマンドを実行してください'
    rp_codex='他の機能は使えます。Codex の使用前に実行してください'
    ;;
  es*)
    rp_option='Opción desconocida'
    rp_user='Instala con una cuenta sin privilegios.'
    rp_systemd='Inicia sesión en un terminal con servicios de usuario de systemd y vuelve a intentarlo. No se cambió nada.'
    rp_none='No hay una versión anterior.'
    rp_swap='No se pueden restaurar los archivos anteriores.'
    rp_retry='La versión anterior no arrancó. Se reiniciará la actual.'
    rp_service='Error al reiniciar. Consulta el registro con'
    rp_restored='Se restauró la versión anterior.'
    rp_cpu='CPU no compatible.'
    rp_arch='Descarga el paquete para esta CPU.'
    rp_sums='Falta SHA256SUMS. Extrae de nuevo en una carpeta vacía.'
    rp_tool='Instala sha256sum o shasum para verificar los archivos.'
    rp_bad='Falló la verificación. Descarga de nuevo y extrae en una carpeta vacía.'
    rp_web='La carpeta web no es válida.'
    rp_restore='Falló la instalación. Revirtiendo los cambios.'
    rp_files='No se pudieron reemplazar los archivos. Cambios revertidos.'
    rp_start='La versión nueva no arrancó. Cambios revertidos.'
    rp_enable='Instalado y en ejecución. No se pudo activar el inicio automático.'
    rp_disable='Instalado y en ejecución. No se pudo desactivar el inicio automático.'
    rp_on='Se inicia al entrar. Para desactivar'
    rp_off='En ejecución. Para iniciar al entrar'
    rp_rollback='Para restaurar la versión anterior'
    rp_open='Abre esta página y ejecuta el comando de autorización en el equipo anfitrión'
    rp_codex='Puedes usar otras funciones. Antes de usar Codex, ejecuta'
    ;;
  fr*)
    rp_option='Option inconnue'
    rp_user='Installez avec un compte utilisateur standard.'
    rp_systemd='Ouvrez une session avec les services utilisateur systemd et réessayez. Aucun changement.'
    rp_none='Aucune version précédente.'
    rp_swap='Impossible de restaurer les anciens fichiers.'
    rp_retry='La version précédente ne démarre pas. Redémarrage de la version actuelle.'
    rp_service='Échec du redémarrage. Consultez le journal avec'
    rp_restored='Version précédente restaurée.'
    rp_cpu='Processeur non pris en charge.'
    rp_arch='Téléchargez le paquet adapté à ce processeur.'
    rp_sums='SHA256SUMS est absent. Extrayez à nouveau dans un dossier vide.'
    rp_tool='Installez sha256sum ou shasum pour vérifier les fichiers.'
    rp_bad='Échec de la vérification. Téléchargez à nouveau et extrayez dans un dossier vide.'
    rp_web='Dossier web non valide.'
    rp_restore='Échec de l’installation. Annulation des modifications.'
    rp_files='Échec du remplacement des fichiers. Modifications annulées.'
    rp_start='La nouvelle version ne démarre pas. Modifications annulées.'
    rp_enable='Installation et démarrage réussis. Activation du démarrage automatique impossible.'
    rp_disable='Installation et démarrage réussis. Désactivation du démarrage automatique impossible.'
    rp_on='Démarrage à la connexion. Pour désactiver'
    rp_off='En cours d’exécution. Pour démarrer à la connexion'
    rp_rollback='Pour restaurer la version précédente'
    rp_open='Ouvrez cette page et exécutez la commande d’autorisation sur l’hôte'
    rp_codex='Les autres fonctions restent disponibles. Avant d’utiliser Codex, exécutez'
    ;;
  zh-hant*|zh-tw*|zh-hk*|zh-mo*)
    rp_option='未知選項'
    rp_user='請使用一般使用者帳號安裝。'
    rp_systemd='請登入可使用 systemd 使用者服務的終端機後重試。未做任何變更。'
    rp_none='沒有先前的版本。'
    rp_swap='無法還原先前的檔案。'
    rp_retry='舊版本啟動失敗。正在重新啟動目前版本。'
    rp_service='重新啟動失敗。查看記錄的指令'
    rp_restored='已還原舊版本。'
    rp_cpu='不支援此處理器。'
    rp_arch='請下載適用於此處理器的套件。'
    rp_sums='缺少 SHA256SUMS。請重新解壓縮到空資料夾。'
    rp_tool='請安裝 sha256sum 或 shasum 以驗證檔案。'
    rp_bad='檔案驗證失敗。請重新下載並解壓縮到空資料夾。'
    rp_web='web 資料夾無效。'
    rp_restore='安裝失敗。正在復原變更。'
    rp_files='檔案取代失敗。已復原變更。'
    rp_start='新版本啟動失敗。已復原變更。'
    rp_enable='已安裝並啟動。無法開啟自動啟動。'
    rp_disable='已安裝並啟動。無法關閉自動啟動。'
    rp_on='已開啟登入時自動啟動。關閉指令'
    rp_off='正在執行。開啟登入時自動啟動的指令'
    rp_rollback='還原舊版本的指令'
    rp_open='開啟此頁面並在主機上執行授權指令'
    rp_codex='其他功能可用。使用 Codex 前請執行'
    ;;
  zh*)
    rp_option='未知选项'
    rp_user='请使用普通用户安装。'
    rp_systemd='请登录可用 systemd 用户服务的终端后重试。未做任何更改。'
    rp_none='没有以前的版本。'
    rp_swap='无法恢复之前的文件。'
    rp_retry='旧版本启动失败。正在重启当前版本。'
    rp_service='重新启动失败。查看日志的命令'
    rp_restored='已恢复旧版本。'
    rp_cpu='不支持此处理器。'
    rp_arch='请下载适合此处理器的软件包。'
    rp_sums='缺少 SHA256SUMS。请重新解压到空文件夹。'
    rp_tool='请安装 sha256sum 或 shasum 以校验文件。'
    rp_bad='文件校验失败。请重新下载并解压到空文件夹。'
    rp_web='web 文件夹无效。'
    rp_restore='安装失败。正在撤销更改。'
    rp_files='文件替换失败。已撤销更改。'
    rp_start='新版本启动失败。已撤销更改。'
    rp_enable='已安装并启动。无法开启自动启动。'
    rp_disable='已安装并启动。无法关闭自动启动。'
    rp_on='已开启登录时自动启动。关闭命令'
    rp_off='正在运行。开启登录时自动启动的命令'
    rp_rollback='恢复旧版本的命令'
    rp_open='打开此页面并在主机上运行授权命令'
    rp_codex='其他功能可用。使用 Codex 前请运行'
    ;;
  *)
    rp_option='Unknown option'
    rp_user='Install as a regular user.'
    rp_systemd='Sign in to a shell with systemd user services enabled and try again. Nothing changed.'
    rp_none='No previous installation.'
    rp_swap='Cannot restore the previous files.'
    rp_retry='Previous version failed to start. Restarting the current version.'
    rp_service='Restart failed. Check the log with'
    rp_restored='Previous version restored.'
    rp_cpu='Unsupported CPU.'
    rp_arch='Download the package for this CPU.'
    rp_sums='Missing SHA256SUMS. Extract again in an empty folder.'
    rp_tool='Install sha256sum or shasum to verify files.'
    rp_bad='File verification failed. Download again and extract into an empty folder.'
    rp_web='Invalid web folder.'
    rp_restore='Installation failed. Reverting changes.'
    rp_files='Could not replace files. Changes reverted.'
    rp_start='New version failed to start. Changes reverted.'
    rp_enable='Installed and running. Could not enable automatic startup.'
    rp_disable='Installed and running. Could not disable automatic startup.'
    rp_on='Starts at sign-in. To disable'
    rp_off='Running now. To start at sign-in'
    rp_rollback='To restore the previous version'
    rp_open='Open this page and run the approval command on the host'
    rp_codex='Other features are available. Before using Codex, run'
    ;;
esac
umask 077
cd "$(dirname "$0")"
autostart=keep
rollback=0
for a in "$@"; do
  case "$a" in
    --autostart) autostart=on ;;
    --no-autostart) autostart=off ;;
    --rollback) rollback=1 ;;
    *) printf '%s\n' "$rp_option: $a" >&2; exit 2 ;;
  esac
done
[ "$(id -u)" != 0 ] || { printf '%s\n' "$rp_user"; exit 1; }
base="$HOME/.local/share/railpunch-preview"
unit="$HOME/.config/systemd/user"
svc=railpunch-preview.service
command -v systemctl >/dev/null 2>&1 && systemctl --user show-environment >/dev/null 2>&1 || {
  printf '%s\n' "$rp_systemd" >&2
  exit 1
}
was_enabled=0
if systemctl --user is-enabled --quiet "$svc" 2>/dev/null; then was_enabled=1; fi
had_unit=0
if [ -f "$unit/$svc" ]; then had_unit=1; fi

set_enable() { # on|off
  if [ "$1" = on ]; then systemctl --user enable "$svc" >/dev/null 2>&1 || true
  else systemctl --user disable "$svc" >/dev/null 2>&1 || true; fi
}
wait_active() {
  sleep 3
  systemctl --user is-active --quiet "$svc"
}

# 실패하면 앞서 교환한 파일도 원위치로 돌린다.
exchange() {
  [ ! -e "$1.cur" ] && mv "$1" "$1.cur" || return 1
  if ! mv "$2" "$1"; then
    mv "$1.cur" "$1"
    return 1
  fi
  if ! mv "$1.cur" "$2"; then
    mv "$1" "$2" && mv "$1.cur" "$1"
    return 1
  fi
}
switch_version() {
  exchange "$base/railpunch" "$base/railpunch.prev" || return 1
  if exchange "$base/web" "$base/web.prev"; then
    # 초기 설치기에 서비스 백업이 없으면 현재 설정을 유지한다.
    if [ ! -f "$base/unit.prev" ] || exchange "$unit/$svc" "$base/unit.prev"; then
      return 0
    fi
    exchange "$base/web" "$base/web.prev"
  fi
  exchange "$base/railpunch" "$base/railpunch.prev"
  return 1
}

# 수동 설치·복귀 직후에는 이전 자동 업데이트의 복구·설치보다 사용자 선택이 우선한다.
mark_manual() {
  if [ -d "$base/.updates" ]; then
    : > "$base/.updates/manual"
  fi
}
if [ "$rollback" = 1 ]; then
  [ -f "$base/railpunch.prev" ] && [ -d "$base/web.prev" ] || { printf '%s\n' "$rp_none" >&2; exit 1; }
  mark_manual
  switch_version || { printf '%s\n' "$rp_swap" >&2; exit 1; }
  if ! { systemctl --user daemon-reload && systemctl --user restart "$svc" && wait_active; }; then
    printf '%s\n' "$rp_retry" >&2
    switch_version && systemctl --user daemon-reload && systemctl --user restart "$svc" && wait_active ||
      printf '%s\n' "$rp_service: journalctl --user -u railpunch-preview" >&2
    exit 1
  fi
  printf '%s\n' "$rp_restored"
  exit 0
fi

case "$(uname -m)" in
  aarch64|arm64) arch=arm64 ;;
  x86_64) arch=amd64 ;;
  *) printf '%s\n' "$rp_cpu" >&2; exit 1 ;;
esac
[ "$(cat arch 2>/dev/null)" = "$arch" ] || { printf '%s\n' "$rp_arch" >&2; exit 1; }

# 1. 풀린 파일 확인: 아무것도 바꾸기 전에 한다
[ -f SHA256SUMS ] || { printf '%s\n' "$rp_sums" >&2; exit 1; }
if command -v sha256sum >/dev/null 2>&1; then sums='sha256sum -c --quiet SHA256SUMS'
elif command -v shasum >/dev/null 2>&1; then sums='shasum -a 256 -c -s SHA256SUMS'
else printf '%s\n' "$rp_tool" >&2; exit 1; fi
$sums >/dev/null 2>&1 || { printf '%s\n' "$rp_bad" >&2; exit 1; }
[ -f web/index.html ] && [ -f web/connect.html ] || { printf '%s\n' "$rp_web" >&2; exit 1; }

mkdir -p "$base/state" "$unit" "$HOME/.local/bin"
# 2. 새 파일은 임시 폴더에 완성한 뒤 이름을 바꿔 넣는다. 옛 web 파일이 남지 않도록 폴더째 바꾼다.
stage=$(mktemp -d "$base/.stage.XXXXXX")
trap 'rm -rf -- "$stage"' EXIT
install -m 700 railpunch "$stage/railpunch"
cp -R web "$stage/web"
cat > "$stage/unit" <<'UNIT'
[Unit]
Description=Railpunch private host preview
After=network.target
[Service]
Type=simple
# Terminal holders outlive the server. Close sessions in Railpunch before uninstalling.
KillMode=process
UMask=0077
WorkingDirectory=%h/.local/share/railpunch-preview
Environment="PATH=%h/.local/bin:/usr/local/bin:/usr/bin:/bin"
ExecStart="%h/.local/share/railpunch-preview/railpunch" -host-preview -addr 127.0.0.1:14317 -origin http://127.0.0.1:14317 -state "%h/.local/share/railpunch-preview/state" -web "%h/.local/share/railpunch-preview/web"
Restart=on-failure
RestartSec=4
[Install]
WantedBy=default.target
UNIT

had_bin=0
if [ -f "$base/railpunch" ]; then had_bin=1; fi
backup_ready=0
restore() {
  [ "$backup_ready" = 1 ] || return 0
  printf '%s\n' "$rp_restore" >&2
  if [ "$had_bin" = 1 ]; then
    if [ -d "$base/web.prev" ]; then rm -rf "$base/web"; mv "$base/web.prev" "$base/web"; fi
    if [ -f "$base/railpunch.prev" ]; then mv -f "$base/railpunch.prev" "$base/railpunch"; fi
    if [ -f "$base/unit.prev" ]; then cp "$base/unit.prev" "$unit/$svc.new" && mv "$unit/$svc.new" "$unit/$svc"; fi
    systemctl --user daemon-reload || true
    if [ "$was_enabled" = 1 ]; then set_enable on; else set_enable off; fi
    systemctl --user restart "$svc" 2>/dev/null || true
  else
    systemctl --user disable --now "$svc" >/dev/null 2>&1 || true
    rm -rf "$base/web" "$base/railpunch" "$unit/$svc"
    systemctl --user daemon-reload || true
  fi
}

swap() {
  if [ "$had_bin" = 1 ]; then
    cp -p "$base/railpunch" "$stage/railpunch.prev" &&
    if [ "$had_unit" = 1 ]; then cp "$unit/$svc" "$stage/unit.prev"; fi
  fi &&
  rm -rf "$base/web.prev" "$base/railpunch.prev" "$base/unit.prev" &&
  if [ "$had_bin" = 1 ]; then
    mv "$stage/railpunch.prev" "$base/railpunch.prev" &&
    if [ "$had_unit" = 1 ]; then mv "$stage/unit.prev" "$base/unit.prev"; fi &&
    if [ -d "$base/web" ]; then mv "$base/web" "$base/web.prev"; else mkdir "$base/web.prev"; fi
  fi &&
  backup_ready=1 &&
  mv -f "$stage/railpunch" "$base/railpunch" &&
  mv "$stage/web" "$base/web" &&
  cp "$stage/unit" "$unit/$svc.new" &&
  mv "$unit/$svc.new" "$unit/$svc" &&
  cat > "$stage/approve" <<'APP' &&
#!/bin/sh
base="$HOME/.local/share/railpunch-preview"
exec "$base/railpunch" -state "$base/state" -approve-browser
APP
  chmod 700 "$stage/approve" &&
  mv "$stage/approve" "$HOME/.local/bin/railpunch-preview-approve"
}
mark_manual
if ! swap; then
  restore
  printf '%s\n' "$rp_files" >&2
  exit 1
fi

# 3. 시작하고, 켜지지 않으면 되돌린다
if ! { systemctl --user daemon-reload && systemctl --user restart "$svc" && wait_active; }; then
  restore
  printf '%s\n' "$rp_start" >&2
  exit 1
fi
if [ -f "$base/web/host-version.txt" ]; then cat "$base/web/host-version.txt"; fi
case "$autostart" in
  on) systemctl --user enable "$svc" >/dev/null 2>&1 || { printf '%s\n' "$rp_enable" >&2; exit 1; } ;;
  off) systemctl --user disable "$svc" >/dev/null 2>&1 || { printf '%s\n' "$rp_disable" >&2; exit 1; } ;;
  keep) if [ "$had_unit" = 0 ] || [ "$was_enabled" = 1 ]; then set_enable on; fi ;;
esac
if systemctl --user is-enabled --quiet "$svc" 2>/dev/null; then
  printf '%s\n' "$rp_on: ./install.sh --no-autostart"
else
  printf '%s\n' "$rp_off: ./install.sh --autostart"
fi
printf '%s\n' "$rp_rollback: ./install.sh --rollback"
printf '%s\n' "$rp_open: http://127.0.0.1:14317/connect.html · ~/.local/bin/railpunch-preview-approve"
if ! PATH="$HOME/.local/bin:$PATH" ./codex-sandbox.sh check; then
  printf '%s\n' "$rp_codex: ./codex-sandbox.sh check" >&2
fi
