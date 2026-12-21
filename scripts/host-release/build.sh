#!/bin/bash
# Windows·Linux 정식판 묶음을 build/host-release에 만든다. 시험판(scripts/host-preview, build/ports)은 건드리지 않는다.
# 사용: 저장소 루트에서 scripts/host-release/build.sh   (먼저 cd web && npm ci)
# 설치·시작·승인·업데이트·롤백 스크립트는 시험판 것을 transform.pl로 바꿔 쓴다(이름·경로·실행 인자만 다름).
# 기본은 미서명(SHA-256 목록은 손상 확인용). 서명은 RAILPUNCH_SIGN_WINDOWS=1·RAILPUNCH_SIGN_LINUX=1로 명시할 때만(scripts/signing/README.md).
# 서명을 켰는데 실패하면 빌드가 멈춘다. 이 스크립트는 아무것도 올리지 않는다.
set -euo pipefail
cd "$(dirname "$0")/../.."
here=scripts/host-release
src=scripts/host-preview
out="$PWD/build/host-release"
targets=(linux-arm64 linux-amd64)
case "${1:-}" in
  --linux-only)
    [[ -z "${RAILPUNCH_SIGN_WINDOWS:-}" ]] || { echo 'Linux 전용 빌드와 Windows 서명을 함께 지정할 수 없습니다.' >&2; exit 1; }
    out="$PWD/build/host-release-linux"
    ;;
  "") targets+=(windows-amd64)
    command -v makensis >/dev/null || { echo 'Windows 설치본을 만들려면 NSIS 3이 필요합니다.' >&2; exit 1; }
    ;;
  *) echo '사용: build.sh [--linux-only]' >&2; exit 1 ;;
esac
build_date=$(date -u +%F)
# 표시 버전은 서명 목록의 증가 순번이나 설치 폴더의 빌드 ID와 구분한다.
version=${RAILPUNCH_VERSION:-1.5.0}
[[ "$version" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(\.[1-9][0-9]*)?$ ]] ||
  { echo 'RAILPUNCH_VERSION 형식을 확인하세요.' >&2; exit 1; }
# buildDate: 라이선스 업데이트 기간 검사(license.go). hostReleaseBuild: 정식판 빌드 표시(서버 -host-release와 짝)
ldflags="-X main.buildDate=$build_date -X main.hostReleaseBuild=1"
mkdir -p "$out"
# 서명용 개인키는 빌드에 전달하지 않는다. 내부 미서명 빌드에서만 피드 설정 생략 가능.
feed=${RAILPUNCH_UPDATE_URL:-}
key=${RAILPUNCH_UPDATE_PUBLIC_KEY:-}
serial=${RAILPUNCH_UPDATE_SERIAL:-}
if [[ -n "$feed$key$serial" || "${RAILPUNCH_SIGN_WINDOWS:-}" == 1 || "${RAILPUNCH_SIGN_LINUX:-}" == 1 ]]; then
  [[ "$feed" =~ ^https://[A-Za-z0-9.-]+(/[A-Za-z0-9._/-]*)?$ && "$serial" =~ ^[1-9][0-9]{0,17}$ ]] ||
    { echo '업데이트 주소와 빌드 순번을 확인하세요.' >&2; exit 1; }
  python3 - "$key" <<'PYKEY'
import base64,sys
b=base64.b64decode(sys.argv[1],validate=True)
if len(b)!=32 or not any(b) or base64.b64encode(b).decode()!=sys.argv[1]: sys.exit("Ed25519 공개키를 확인하세요.")
PYKEY
  ldflags="$ldflags -X main.hostUpdateURL=$feed -X main.hostUpdateKey=$key -X main.hostUpdateSerial=$serial"
fi
command -v perl >/dev/null || { echo 'perl이 필요합니다.' >&2; exit 1; }
sign=scripts/signing/host-sign.sh
for v in RAILPUNCH_SIGN_WINDOWS RAILPUNCH_SIGN_LINUX; do # 1 또는 빈 값만. 오타로 조용히 미서명이 되지 않게
  case "${!v:-}" in ''|1) ;; *) echo "$v 는 1 또는 빈 값이어야 합니다." >&2; exit 1 ;; esac
done

# 1. 변환을 먼저 모두 시험한다: 시험판 스크립트가 바뀌어 규칙이 맞지 않으면 빌드 전에 멈춘다
conv="$(mktemp -d "$out/conv.XXXXXXXX")"
trap 'rm -rf -- "$conv"' EXIT
for f in install.sh codex-sandbox.sh connect.html connect.js "$src"/*.cmd; do
  f=$(basename "$f")
  perl "$here/transform.pl" "$f" < "$src/$f" > "$conv/$f"
done
sh -n "$conv/install.sh"
sh -n "$conv/codex-sandbox.sh"

# 2. 웹 빌드와 오픈소스 고지
(cd web && RAILPUNCH_VERSION="$version" npm run build > "$out/web-build.log") || { tail -20 "$out/web-build.log"; exit 1; }
[ -s web/dist/licenses.html ] || { echo 'web/dist/licenses.html(오픈소스 고지)이 없습니다. cd web && npm run licenses' >&2; exit 1; }
grep -q '<html ' web/dist/index.html || { echo 'index.html에 <html 태그가 없어 OS 표식을 넣을 수 없습니다.' >&2; exit 1; }

# 서버 바이너리에 링크된 Go 모듈이 모두 고지 목록(server/licenses.json)에 같은 판으로 있는지 본다
check_licenses() { # <바이너리>
  go version -m "$1" | awk '$1=="dep"{print $2" "$3} $1=="=>"{print "REPLACED "$2" "$3}' | python3 -c '
import sys, json
known = {(m["path"], m["version"]) for m in json.load(open("server/licenses.json"))["modules"]}
miss = [l.strip() for l in sys.stdin if l.strip() and tuple(l.split()[:2]) not in known]
if miss:
    print("오픈소스 고지에 없는 Go 모듈: " + ", ".join(miss) + " · scripts/server-licenses.sh 뒤 cd web && npm run licenses", file=sys.stderr)
    sys.exit(1)
'
}

rm -f "$out/install.exe" "$out/install.exe.sha256" "$out"/railpunch-*.tar.gz "$out"/railpunch-*.zip "$out"/SHA256SUMS "$out"/SHA256SUMS.asc
names=()
for target in "${targets[@]}"; do
  os=${target%-*}
  arch=${target#*-}
  d=$(mktemp -d "$out/pkg.XXXXXXXX")
  trap 'rm -rf -- "$conv" "$d"' EXIT
  cp -R web/dist "$d/web"
  cp "$conv/connect.html" "$conv/connect.js" "$d/web/"
  printf 'Railpunch %s\n' "$version" > "$d/web/host-version.txt"
  # 호스트에서 바로 연 화면이 OS를 알게 한다(web/src/model.ts builtOS). 휴대폰·허브 화면은 서버의 os 값을 쓴다.
  sed "s/<html /<html data-host-preview=\"$os\" /" web/dist/index.html > "$d/web/index.html"
  cp "$here/README.md" "$d/README.md"
  cp web/dist/licenses.html "$d/THIRD-PARTY-NOTICES.html"
  exe=railpunch
  if [[ "$os" == windows ]]; then exe=railpunch.exe; fi
  (cd server && GOOS=$os GOARCH=$arch CGO_ENABLED=0 go build -trimpath -ldflags "$ldflags" -o "$d/$exe" .)
  check_licenses "$d/$exe"
  # 서명 자리: Authenticode는 manifest·해시를 만들기 전에 한다(서명이 exe 바이트를 바꾼다). Linux 분리 서명은 맨 끝 SHA256SUMS에.
  if [[ "$os" == windows && "${RAILPUNCH_SIGN_WINDOWS:-}" == 1 ]]; then
    "$sign" windows-sign "$d/railpunch.exe"
  fi
  if [[ "$os" == windows ]]; then
    (cd "$d" && find railpunch.exe web -type f -print0 | LC_ALL=C sort -z | while IFS= read -r -d '' f; do
      printf '%s %s\n' "$(shasum -a 256 "$f" | cut -d' ' -f1)" "$(printf '%s' "$f" | tr / '\\')"
    done > manifest.txt)
    ver=$(cd "$d" && find . -type f -print0 | LC_ALL=C sort -z | xargs -0 shasum -a 256 | shasum -a 256 | cut -c1-24)
    exesha=$(shasum -a 256 "$d/railpunch.exe" | cut -d' ' -f1)
    mansha=$(shasum -a 256 "$d/manifest.txt" | cut -d' ' -f1)
    for script in "$src"/*.cmd; do
      b=$(basename "$script")
      # cmd는 CRLF 줄바꿈이어야 label·goto가 안전하다. 글은 UTF-8(스크립트가 chcp 65001)
      sed -e "s/BUILD_ID/$ver/g" -e "s/EXE_SHA256_ID/$exesha/g" -e "s/MANIFEST_SHA256_ID/$mansha/g" "$conv/$b" \
        | awk '{printf "%s\r\n",$0}' > "$d/$b"
    done
    # ZIP은 기존 업데이트 피드의 입력이다. 첫 설치용 실행 파일에도 같은 내용을 넣는다.
    fileversion=$version
    if [[ "$version" != *.*.*.* ]]; then fileversion="$version.0"; fi
    makensis -V2 -WX "-DVERSION=$version" "-DFILEVERSION=$fileversion" "-DPAYLOAD=$d" \
      "-DOUTPUT=$conv/install.exe" "$here/install.nsi"
    if [[ "${RAILPUNCH_SIGN_WINDOWS:-}" == 1 ]]; then
      "$sign" windows-sign "$conv/install.exe"
    fi
    mv "$conv/install.exe" "$out/install.exe"
    (cd "$out" && shasum -a 256 install.exe > install.exe.sha256)
    name=railpunch-$target.zip
    (cd "$d" && zip -qr "$out/$name.new" .)
  else
    echo "$arch" > "$d/arch"
    install -m 755 "$conv/install.sh" "$d/install.sh"
    install -m 755 "$conv/codex-sandbox.sh" "$d/codex-sandbox.sh"
    (cd "$d" && find . -type f ! -name SHA256SUMS -print0 | LC_ALL=C sort -z | xargs -0 shasum -a 256 > SHA256SUMS)
    name=railpunch-$target.tar.gz
    # tar에 빌드 계정 이름과 UID/GID가 들어가지 않도록 한다.
    if tar --version | grep -q 'GNU tar'; then owner=(--owner=0 --group=0); else owner=(--uid 0 --gid 0); fi
    COPYFILE_DISABLE=1 tar --no-xattrs --numeric-owner "${owner[@]}" -czf "$out/$name.new" -C "$d" .
  fi
  mv "$out/$name.new" "$out/$name"
  names+=("$name")
  rm -rf -- "$d"
  trap 'rm -rf -- "$conv"' EXIT
  echo "Built $name"
done
(cd "$out" && shasum -a 256 "${names[@]}" > SHA256SUMS.new && mv SHA256SUMS.new SHA256SUMS)
if [[ "${RAILPUNCH_SIGN_LINUX:-}" == 1 ]]; then
  # 실패하면 SHA256SUMS를 지워 미서명 결과가 완성본처럼 남지 않게 한다
  "$sign" linux-sign "$out/SHA256SUMS" || { rm -f "$out/SHA256SUMS" "$out/SHA256SUMS.asc"; exit 1; }
fi
echo "$version" > "$out/VERSION"
echo "$build_date" > "$out/BUILD_DATE"
if [[ -n "$feed" ]]; then
  echo "$serial" > "$out/UPDATE_SERIAL"
  echo "$key" > "$out/UPDATE_PUBLIC_KEY"
else
  rm -f "$out/UPDATE_SERIAL" "$out/UPDATE_PUBLIC_KEY"
fi
echo "Wrote $out (buildDate $build_date)"
