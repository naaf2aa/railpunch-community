#!/bin/bash
# 임시 홈과 모의 systemd에서 설치·업데이트·양방향 롤백과 시작 실패를 시험한다.
set -euo pipefail
cd "$(dirname "$0")/../.."
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
export HOME="$tmp/test home"
mkdir -p "$HOME/bin" "$tmp/pkg/web"
export PATH="$HOME/bin:/usr/bin:/bin:/usr/sbin:/sbin"
cat > "$HOME/bin/systemctl" <<'MOCK'
#!/bin/sh
set -eu
[ "$1" = --user ]
case "$2" in
  daemon-reload) cp "$HOME/.config/systemd/user/railpunch.service" "$HOME/loaded" ;;
  restart) cmp "$HOME/.config/systemd/user/railpunch.service" "$HOME/loaded" ;;
  is-active) ! grep -q broken "$HOME/loaded" ;;
  enable) touch "$HOME/enabled" ;;
  disable) rm -f "$HOME/enabled" ;;
  is-enabled) test -f "$HOME/enabled" ;;
  show-environment) exit 0 ;;
  *) exit 2 ;;
esac
MOCK
printf '#!/bin/sh\nexit 0\n' > "$HOME/bin/sleep"
chmod 700 "$HOME/bin/"*
perl scripts/host-release/transform.pl install.sh < scripts/host-preview/install.sh > "$tmp/pkg/install.sh"
cd "$tmp/pkg"
case "$(uname -m)" in x86_64) echo amd64 ;; *) echo arm64 ;; esac > arch
touch web/connect.html
printf '#!/bin/sh\nexit 0\n' > codex-sandbox.sh
chmod 700 codex-sandbox.sh
base="$HOME/.local/share/railpunch"
unit="$HOME/.config/systemd/user/railpunch.service"
upgrade() {
  echo "$1" > railpunch
  echo "$1" > web/index.html
  shasum -a 256 railpunch web/index.html web/connect.html > SHA256SUMS
  shift
  sh install.sh "$@"
}
check() {
  test "$(cat "$base/railpunch")" = "$1"
  test "$(cat "$base/web/index.html")" = "$1"
  cmp "$unit" "$HOME/loaded"
  test ! -e "$HOME/enabled"
}
upgrade first
test -e "$HOME/enabled"
echo '# first' >> "$unit"
mkdir "$base/.updates"
touch "$base/.updates/starting" "$base/.updates/pending.json"
upgrade second --no-autostart
test -f "$base/.updates/manual"
# 직전 판이 실행 불가능한 상태여도 수동 선택이 먼저다.
pre=$(sed -n "s|^ExecStartPre=-/bin/sh -c '\(.*\)'$|\1|p" "$unit")
test -n "$pre"
(cd "$base" && sh -c "$pre")
unlink "$base/.updates/manual"
check second
sh install.sh --rollback
test -f "$base/.updates/manual"
check first
grep -q '# first' "$unit"
sh install.sh --rollback
check second
! grep -q '# first' "$unit" || exit 1
echo '# broken' >> "$base/unit.prev"
if sh install.sh --rollback; then exit 1; fi
check second
grep -q '# broken' "$base/unit.prev"
# 백업 복사가 일부만 쓰고 실패해도 현재 판을 그대로 쓸 수 있어야 한다.
cat > "$HOME/bin/cp" <<'MOCK'
#!/bin/sh
for dest do :; done
case "$dest" in
  */"$FAIL_BACKUP.prev") printf truncated > "$dest"; exit 1 ;;
esac
exec /bin/cp "$@"
MOCK
chmod 700 "$HOME/bin/cp"
cp "$unit" "$HOME/unit-good"
for FAIL_BACKUP in railpunch unit; do
  export FAIL_BACKUP
  if upgrade third --no-autostart; then exit 1; fi
  check second
  cmp "$unit" "$HOME/unit-good"
done
echo 'Linux rollback OK'
