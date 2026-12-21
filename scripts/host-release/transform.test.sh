#!/bin/bash
# 정식판 변환 시험(빌드 없음): scripts/host-release/transform.test.sh
# 시험판 스크립트를 그대로 변환해 정식판 인자·이름이 들어가고 시험판 흔적이 없는지, 어긋난 입력은 멈추는지 본다.
set -uo pipefail
cd "$(dirname "$0")/../.."
tr=scripts/host-release/transform.pl
src=scripts/host-preview
t=$(mktemp -d); trap 'rm -rf -- "$t"' EXIT
fail=0
ok() { printf 'ok   %s\n' "$1"; }
bad() { printf 'FAIL %s\n' "$1"; fail=1; }
has() { grep -qF -- "$2" "$t/$1" && ok "$1: $2" || bad "$1에 「$2」 없음"; }
hasnt() { grep -qF -- "$2" "$t/$1" && bad "$1에 「$2」 남음" || ok "$1: 「$2」 없음"; }

files="install.sh codex-sandbox.sh connect.html connect.js"
for f in "$src"/*.cmd; do files="$files $(basename "$f")"; done
for f in $files; do
  perl "$tr" "$f" < "$src/$f" > "$t/$f" 2> "$t/$f.err" && ok "변환 $f" || bad "변환 $f: $(cat "$t/$f.err")"
done
args='-host-release -edition release -addr 127.0.0.1:14317 -origin http://127.0.0.1:14317,https://app.railpun.ch'
has install.sh "$args"
has install.sh 'base="$HOME/.local/share/railpunch"'
has install.sh 'exec "$base/railpunch" -approve-browser'
has install.sh 'railpunch-approve'
has install.sh 'cat "$base/web/host-version.txt"'
has install.cmd 'type "%DEST%\web\host-version.txt"'
has install.sh 'ExecStartPre=-/bin/sh'
has install.sh 'if test -f .updates/manual; then exit 0;'
has start-host.cmd 'if exist ".updates\manual" goto update_done'
has install.sh 'exec ./railpunch.prev host-update'
has install.sh 'exec ./railpunch host-update'
has install.sh '$base/.updates/manual'
has start-host.cmd 'if exist ".updates\starting" call :pick previous.txt'
has start-host.cmd '"%HOST%\railpunch.exe" host-update'
has install.cmd 'type nul >".updates\manual"'
has rollback.cmd 'type nul >".updates\manual"'
has start-host.cmd "\"%%RP_EXE%%\" $args -web"
has start-host.cmd "\$a='$args -web '"
has install.cmd 'set "BASE=%LOCALAPPDATA%\Railpunch"'
has autostart.cmd 'set "NAME=Railpunch"'
has approve.cmd 'railpunch.exe" -approve-browser'
has connect.js "'/api/host-login'"
# 설치 확인은 PowerShell 한 번(파일마다 certutil 금지), 경로는 환경 변수로만
has install.cmd 'powershell.exe -NoProfile -NonInteractive -Command "'
has install.cmd 'call :verify SRC'
has install.cmd 'call :verify STAGE'
has install.cmd 'call :verify DEST'
has install.cmd '[Environment]::GetEnvironmentVariable($env:RP_VKEY)'
has install.cmd 'StartsWith($r,[StringComparison]::OrdinalIgnoreCase)'
hasnt install.cmd 'ExecutionPolicy'
hasnt install.cmd ':check'
[ "$(grep -c certutil "$t/install.cmd")" = 1 ] && ok 'install.cmd: certutil은 manifest 한 번뿐' || bad 'install.cmd: certutil이 manifest 확인 밖에도 남음'
for f in $files; do
  for w in preview Preview -state RP_STATE; do hasnt "$f" "$w"; done
done
sh -n "$t/install.sh" && ok 'install.sh 문법' || bad 'install.sh 문법'
bash -n scripts/host-release/build.sh && ok 'build.sh 문법' || bad 'build.sh 문법'

# chcp 65001은 콘솔 전체 설정이다. 부모 PowerShell로 새면 그 뒤 파이프 입력에 BOM이 붙어
# -approve-browser가 지문 형식 오류를 낸다. 시작 전 코드 페이지를 기억하고, 모든 끝냄은 :quit 한 곳에서 되돌린다.
for f in start-host.cmd approve.cmd install.cmd rollback.cmd autostart.cmd; do
  for d in "$src" "$t"; do
    awk '
      /^for \/f .*\(.chcp.\) do set \/a "OLDCP=%%c"/ && !cp { saved=NR }
      /^chcp 65001 >nul/ { cp=NR }
      /^:quit/ { q=NR }
      !q && /exit \/b/ { early=NR }
      q && NR==q+1 && $0 ~ /^if defined OLDCP if not "%OLDCP%"=="65001" chcp %OLDCP% >nul & exit \/b %RC%/ { restore=1 }
      q && NR==q+2 && $0 ~ /^exit \/b %RC%/ { tail=1 }
      END { exit !(saved && cp && saved < cp && q && !early && restore && tail) }
    ' "$d/$f" && ok "$d/$f: 코드 페이지 기억·:quit에서 복원" || bad "$d/$f: 코드 페이지를 되돌리지 않는 끝냄이 있음"
  done
  # chcp 65001 앞 줄은 원래 코드 페이지(949 등 DBCS)로 읽히므로 ASCII만
  sed '/^chcp 65001 >nul/q' "$src/$f" | LC_ALL=C grep -q '[^ -~]' && bad "$f: chcp 65001 앞에 ASCII 밖 글자" || ok "$f: chcp 앞은 ASCII"
  [ "$(head -c3 "$src/$f" | od -An -tx1 | tr -d ' ')" != efbbbf ] && ok "$f: BOM 없음" || bad "$f: 파일 앞에 BOM(@echo off가 깨짐)"
done
[ "$(ls "$src"/*.cmd | wc -l | tr -d ' ')" = 5 ] && ok 'cmd 다섯 개 모두 코드 페이지 검사 대상' || bad 'host-preview에 새 cmd가 생김: 위 코드 페이지 검사 목록에 더하세요'
# :quit 앞 줄들에 바로 끝내는 곳이 생기면 위 검사가 잡는지
sed 's/^  goto quit$/  exit \/b 1/' "$src/start-host.cmd" > "$t/early.cmd"
awk '/^:quit/{q=1} !q && /exit \/b/{e=1} END{exit !e}' "$t/early.cmd" && ok '중간 exit /b 검출' || bad '중간 exit /b를 못 잡음'

# 어긋난 입력은 멈춰야 한다
printf 'echo hi\n' > "$t/new.cmd"
perl "$tr" new.cmd < "$t/new.cmd" > /dev/null 2>&1 && bad '모르는 파일을 통과시킴' || ok '모르는 파일 거부'
sed 's/-host-preview/-host-preview2/' "$src/install.sh" | perl "$tr" install.sh > /dev/null 2>&1 && bad '인자 줄이 바뀐 install.sh를 통과시킴' || ok '인자 줄 불일치 거부'
printf '%s\n' "$(cat "$src/connect.js")" '// preview' | perl "$tr" connect.js > /dev/null 2>&1 && bad '시험판 흔적을 통과시킴' || ok '시험판 흔적 거부'
exit $fail
