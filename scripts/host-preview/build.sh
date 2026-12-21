#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
out="$PWD/build/ports"
mkdir -p "$out"
(cd web && npm run build > "$out/web-build.log") || { tail -20 "$out/web-build.log"; exit 1; }
for target in linux-arm64 linux-amd64 windows-amd64; do
 os=${target%-*}
 arch=${target#*-}
 d=$(mktemp -d "$out/pkg.XXXXXXXX")
 trap 'rm -rf -- "$d"' EXIT
 cp -R web/dist "$d/web"
 cp scripts/host-preview/README.md "$d/"
 cp scripts/host-preview/connect.* "$d/web/"
 sed "s/<html /<html data-host-preview=\"$os\" /" web/dist/index.html > "$d/web/index.html"
 exe=railpunch
 if [[ "$os" == windows ]]; then exe=railpunch.exe; fi
 (cd server && GOOS=$os GOARCH=$arch CGO_ENABLED=0 go build -trimpath -o "$d/$exe" .)
 if [[ "$os" == windows ]]; then
  # 설치 전 무결성 확인용 목록: 해시 + 설치 폴더 기준 상대 경로(\ 구분)
  (cd "$d" && find railpunch.exe web -type f -print0 | LC_ALL=C sort -z | while IFS= read -r -d '' f; do
    printf '%s %s\n' "$(shasum -a 256 "$f" | cut -d' ' -f1)" "$(printf '%s' "$f" | tr / '\\')"
  done > manifest.txt)
  ver=$(cd "$d" && find . -type f -print0 | LC_ALL=C sort -z | xargs -0 shasum -a 256 | shasum -a 256 | cut -c1-24)
  exesha=$(shasum -a 256 "$d/railpunch.exe" | cut -d' ' -f1)
  mansha=$(shasum -a 256 "$d/manifest.txt" | cut -d' ' -f1)
  for script in scripts/host-preview/*.cmd; do
    # cmd는 CRLF 줄바꿈이어야 label·goto가 안전하다
    sed -e "s/BUILD_ID/$ver/g" -e "s/EXE_SHA256_ID/$exesha/g" -e "s/MANIFEST_SHA256_ID/$mansha/g" "$script" \
      | awk '{printf "%s\r\n",$0}' > "$d/$(basename "$script")"
  done
  (cd "$d" && zip -qr "$out/$target.new.zip" .)
  mv "$out/$target.new.zip" "$out/$target.zip"
 else
  echo "$arch" > "$d/arch"
  cp scripts/host-preview/codex-sandbox.sh scripts/host-preview/install.sh "$d/"
  # 설치기가 풀린 파일을 확인하는 목록(자기 자신 제외)
  (cd "$d" && find . -type f ! -name SHA256SUMS -print0 | LC_ALL=C sort -z | xargs -0 shasum -a 256 > SHA256SUMS)
  COPYFILE_DISABLE=1 tar --no-xattrs -czf "$out/$target.tar.gz" -C "$d" .
 fi
 rm -rf -- "$d"
 trap - EXIT
 echo "Built $target"
done
# 내려받은 압축 파일 확인용: sha256sum -c SHA256SUMS (Windows는 certutil -hashfile 파일 SHA256)
(cd "$out" && shasum -a 256 linux-arm64.tar.gz linux-amd64.tar.gz windows-amd64.zip > SHA256SUMS.new && mv SHA256SUMS.new SHA256SUMS)
echo "Wrote $out/SHA256SUMS"
