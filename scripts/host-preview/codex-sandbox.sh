#!/bin/sh
# 관리자 변경은 명시적으로 고른 경우에만 실행한다. 설치기는 check만 호출한다.
set -eu
# RAILPUNCH_LANG이 지정되지 않으면 사용자 메시지 언어를 따른다.
rp_locale=${RAILPUNCH_LANG:-${LC_ALL:-${LC_MESSAGES:-${LANG:-en}}}}
case "$(printf '%s' "$rp_locale" | LC_ALL=C tr 'A-Z_' 'a-z-')" in
  ko*)
    rp_missing='Codex 미설치 · 설치 후 다시 확인하세요.'
    rp_ok='Codex 격리 실행 확인 완료'
    rp_bwrap='관리자가 bubblewrap 패키지를 설치한 뒤 다시 확인하세요.'
    rp_apparmor='Codex 격리 실행 실패. AppArmor 사용자 네임스페이스 제한을 확인하세요.'
    rp_failed='Codex 격리 실행 실패. 오류 확인 명령'
    rp_admin='관리자 권한이 필요합니다.'
    rp_policy='설치한 정책과 달라 중단합니다.'
    rp_owner='root 소유의 시스템 bwrap이 필요합니다. 권한은 0755입니다.'
    rp_existing='기존 정책을 덮어쓰지 않습니다.'
    ;;
  ja*)
    rp_missing='Codex をインストールして再試行してください。'
    rp_ok='Codex のサンドボックス確認に成功しました。'
    rp_bwrap='管理者に bubblewrap のインストールを依頼して再試行してください。'
    rp_apparmor='Codex の隔離に失敗しました。AppArmor のユーザー名前空間制限を確認してください。'
    rp_failed='Codex の隔離に失敗しました。診断コマンド'
    rp_admin='管理者権限が必要です。'
    rp_policy='ポリシーが異なるため中止します。'
    rp_owner='root 所有で権限 0755 の bwrap が必要です。'
    rp_existing='既存のポリシーは変更しません。'
    ;;
  es*)
    rp_missing='Instala Codex y vuelve a intentarlo.'
    rp_ok='Se verificó el entorno aislado de Codex.'
    rp_bwrap='Pide al administrador que instale bubblewrap y vuelve a intentarlo.'
    rp_apparmor='Falló el aislamiento de Codex. Revisa las restricciones de espacios de nombres de usuario de AppArmor.'
    rp_failed='Falló el aislamiento de Codex. Diagnóstico'
    rp_admin='Se requieren permisos de administrador.'
    rp_policy='La política no coincide. Cancelando.'
    rp_owner='bwrap debe pertenecer a root y tener permisos 0755.'
    rp_existing='Se conserva la política actual.'
    ;;
  fr*)
    rp_missing='Installez Codex et réessayez.'
    rp_ok='Vérification du bac à sable Codex réussie.'
    rp_bwrap='Demandez à un administrateur d’installer bubblewrap et réessayez.'
    rp_apparmor='Échec de l’isolation de Codex. Vérifiez les restrictions des espaces de noms utilisateur dans AppArmor.'
    rp_failed='Échec de l’isolation de Codex. Diagnostic'
    rp_admin='Droits d’administration requis.'
    rp_policy='Règle différente. Arrêt.'
    rp_owner='bwrap doit appartenir à root avec le mode 0755.'
    rp_existing='La règle existante est conservée.'
    ;;
  zh-hant*|zh-tw*|zh-hk*|zh-mo*)
    rp_missing='請安裝 Codex 後重試。'
    rp_ok='Codex 沙盒檢查通過。'
    rp_bwrap='請聯絡管理員安裝 bubblewrap 後重試。'
    rp_apparmor='Codex 沙盒失敗。請檢查 AppArmor 使用者命名空間限制。'
    rp_failed='Codex 沙盒失敗。診斷指令'
    rp_admin='需要管理員權限。'
    rp_policy='原則不同。操作已停止。'
    rp_owner='需要 root 擁有且權限為 0755 的 bwrap。'
    rp_existing='保留現有原則。'
    ;;
  zh*)
    rp_missing='请安装 Codex 后重试。'
    rp_ok='Codex 沙盒检查通过。'
    rp_bwrap='请联系管理员安装 bubblewrap 后重试。'
    rp_apparmor='Codex 沙盒失败。请检查 AppArmor 用户命名空间限制。'
    rp_failed='Codex 沙盒失败。诊断命令'
    rp_admin='需要管理员权限。'
    rp_policy='策略不同。操作已停止。'
    rp_owner='需要 root 所有且权限为 0755 的 bwrap。'
    rp_existing='保留现有策略。'
    ;;
  *)
    rp_missing='Install Codex and try again.'
    rp_ok='Codex sandbox check passed.'
    rp_bwrap='Ask an administrator to install bubblewrap and retry.'
    rp_apparmor='Codex sandbox failed. Check AppArmor user namespace restrictions.'
    rp_failed='Codex sandbox failed. To diagnose'
    rp_admin='Administrator privileges required.'
    rp_policy='Policy differs. Stopping.'
    rp_owner='System bwrap must be owned by root with mode 0755.'
    rp_existing='Existing policy left unchanged.'
    ;;
esac
mode=${1:-check}
if [ "$mode" = check ]; then
  command -v codex >/dev/null || { printf '%s\n' "$rp_missing"; exit 2; }
  if codex sandbox -- /bin/true </dev/null >/dev/null 2>&1; then
    printf '%s\n' "$rp_ok"
    exit 0
  fi
  if [ ! -x /usr/bin/bwrap ]; then
    printf '%s\n' "$rp_bwrap"
  elif [ "$(cat /proc/sys/kernel/apparmor_restrict_unprivileged_userns 2>/dev/null || :)" = 1 ]; then
    printf '%s\n' "$rp_apparmor"
  else
    printf '%s\n' "$rp_failed: codex sandbox -- /bin/true"
  fi
  exit 1
fi
PATH=/usr/sbin:/usr/bin:/sbin:/bin
export PATH
[ "$(id -u)" = 0 ] || { printf '%s\n' "$rp_admin" >&2; exit 1; }
name=railpunch-preview-bwrap
file=/etc/apparmor.d/$name
parser=/usr/sbin/apparmor_parser
policy() {
  printf '%s\n' 'abi <abi/4.0>,' "profile $name /usr/bin/bwrap flags=(unconfined) {" '  userns,' '}'
}
case "$mode" in
  remove)
    [ -f "$file" ] && [ ! -L "$file" ] && policy | cmp -s - "$file" || { printf '%s\n' "$rp_policy" >&2; exit 1; }
    if grep -q "^$name " /sys/kernel/security/apparmor/profiles; then "$parser" -R "$file"; fi
    unlink "$file"
    ;;
  install)
    [ "$(cat /proc/sys/kernel/apparmor_restrict_unprivileged_userns)" = 1 ] || exit 1
    [ -f /usr/bin/bwrap ] && [ ! -L /usr/bin/bwrap ] && [ "$(stat -c '%u:%a' /usr/bin/bwrap)" = 0:755 ] || { printf '%s\n' "$rp_owner" >&2; exit 1; }
    [ ! -e "$file" ] && [ ! -L "$file" ] || { printf '%s\n' "$rp_existing" >&2; exit 1; }
    umask 022
    (set -C; policy > "$file")
    if ! "$parser" -a "$file"; then unlink "$file"; exit 1; fi
    ;;
  *) echo 'check | install | remove' >&2; exit 2 ;;
esac
