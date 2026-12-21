#!/bin/bash
# 배포판 Go 서버에 실제로 링크되는 모듈과 라이선스 종류를 server/licenses.json으로 뽑는다(12/7 W87 오픈소스 고지).
# 기준: 배포 대상(darwin/arm64·amd64, linux/arm64·amd64, windows/amd64)마다 빌드한 바이너리의 `go version -m`(dep 줄) 합집합.
# 같은 path@version은 한 번만, path→version 순으로 정렬한다(대상마다 다른 모듈, 예: windows의 go-winio도 들어감). licenseFile은 GOMODCACHE 기준 상대 경로(`go mod download` 뒤 있음).
# Go 표준 라이브러리(BSD-3-Clause, The Go Authors)는 목록에 넣지 않는다(웹 고지 생성기가 넣음).
# 의존성을 바꾼 뒤 다시 돌린다: scripts/server-licenses.sh
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT/server"
TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
TARGETS="darwin/arm64 darwin/amd64 linux/arm64 linux/amd64 windows/amd64"
: > "$TMP/deps"
for t in $TARGETS; do
  os="${t%/*}"; arch="${t#*/}"
  # darwin은 키체인 때문에 CGO가 필요하다(keychain_nocgo.go가 막음). release-mac.sh와 같은 설정, 나머지는 CGO 없이.
  if [ "$os" = darwin ]; then
    carch="$arch"; [ "$arch" = amd64 ] && carch=x86_64
    CGO_ENABLED=1 CC="clang -arch $carch" GOOS="$os" GOARCH="$arch" go build -trimpath -o "$TMP/bin-$os-$arch" .
  else
    CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -o "$TMP/bin-$os-$arch" .
  fi
  go version -m "$TMP/bin-$os-$arch" | awk '$1=="dep"{print $2, $3}' >> "$TMP/deps"
done
go mod download
MC="$(go env GOMODCACHE)"
LC_ALL=C sort -u "$TMP/deps" | python3 -c '
import sys, os, re, json
mc = sys.argv[1]
def spdx(t):
    if "MIT License" in t or "Permission is hereby granted, free of charge" in t: return "MIT"
    if "ISC License" in t or "Permission to use, copy, modify, and/or distribute" in t or "Permission to use, copy, modify, and distribute" in t: return "ISC"
    if "Apache License" in t: return "Apache-2.0"
    if "Mozilla Public License" in t: return "MPL-2.0"
    if "Redistribution and use in source and binary forms" in t:
        return "BSD-3-Clause" if "Neither the name" in t or "endorse or promote" in t else "BSD-2-Clause"
    return "UNKNOWN"
out = []
seen = set()
pairs = sorted({tuple(l.split()) for l in sys.stdin if l.strip()})
for path, ver in pairs:
    if (path, ver) in seen: continue
    seen.add((path, ver))
    esc = re.sub(r"[A-Z]", lambda m: "!" + m.group(0).lower(), path)
    d = os.path.join(mc, esc + "@" + ver)
    f = next((n for n in sorted(os.listdir(d)) if n.upper().startswith(("LICENSE", "COPYING"))), None)
    kind = spdx(open(os.path.join(d, f), errors="replace").read()) if f else "UNKNOWN"
    out.append({"path": path, "version": ver, "spdx": kind, "licenseFile": (esc + "@" + ver + "/" + f) if f else ""})
json.dump({"note": "scripts/server-licenses.sh가 만든다. licenseFile은 $(go env GOMODCACHE) 기준", "modules": out}, open("licenses.json", "w"), ensure_ascii=False, indent=1)
print(len(out), "개, 모르는 라이선스", sum(1 for m in out if m["spdx"] == "UNKNOWN"))
' "$MC"
