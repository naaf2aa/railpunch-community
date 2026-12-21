#!/usr/bin/env bash
# 개발·운영 서버 빌드: go build 뒤 고정 서명(12/13 사용자 결정).
# ad hoc 서명(Identifier a.out)은 빌드마다 바뀌어 macOS 화면 기록·손쉬운 사용 허용이 풀린다.
# 이 Mac에 Developer ID Application 인증서가 있으면 identifier ch.railpun.server로 서명해 허용이 이어지게 한다.
#
# 쓰는 법: scripts/build-server.sh [출력]     출력 기본 hatch-server(상대 경로는 server/ 기준)
#   RP_SIGN_ID="Developer ID Application: …"  서명 인증서를 직접 고름. RP_SIGN_ID=- 이면 ad hoc
# 배포판(release-mac.sh)은 이 스크립트를 쓰지 않는다(배포판 identifier는 그대로).
# 키체인이 열쇠 사용을 묻는 창을 띄우면 사람이 답한다. 이 스크립트는 대신 답하지 않는다.
# 개발·운영 빌드라 타임스탬프는 붙이지 않는다(--timestamp=none, 오프라인에서도 됨). 공증이 필요한 배포판은 release-mac.sh가 붙인다.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="${1:-hatch-server}"
[[ "$OUT" = /* ]] || OUT="$ROOT/server/$OUT"

cd "$ROOT/server"
go build -o "$OUT" .

ID="${RP_SIGN_ID:-}"
if [[ -z "$ID" ]]; then
  ID="$(security find-identity -v -p codesigning 2>/dev/null | sed -n 's/^ *[0-9][0-9]*) [0-9A-F]\{40\} "\(Developer ID Application: .*\)"$/\1/p' | head -n 1 || true)"   # security가 실패해도(pipefail) 멈추지 않고 ad hoc으로 간다
fi

# 옆 railpunch-se(SSH Secure Enclave 도우미): 팀 서명 서버는 같은 팀 + ch.railpun.app.se 서명 도우미만 띄운다(se_codesign_darwin.go).
# 그래서 팀 서명일 때 도우미도 함께 서명한다(12/13 개발총괄 결정). 도우미가 없으면(아직 안 만든 곳) 건너뛴다.
# ad hoc 길에서는 도우미를 건드리지 않는다: ad hoc 서버는 도우미 서명을 보지 않고, 도우미 신원이 바뀌면 SE 키 키체인 항목이 다시 묻는다.
SE="$(dirname "$OUT")/railpunch-se"

if [[ -n "$ID" && "$ID" != "-" ]]; then
  TEAM="$(printf '%s' "$ID" | sed -n 's/.*(\([A-Z0-9]\{10\}\))$/\1/p')"
  [[ -n "$TEAM" ]] || { echo "인증서 이름에서 팀 ID를 찾지 못했습니다(멈춤): $ID" >&2; exit 1; }
  codesign --force --options runtime --timestamp=none --identifier ch.railpun.server --sign "$ID" "$OUT" || { echo "서명에 실패했습니다(멈춤): $ID" >&2; exit 1; }
  echo "서명함: $ID (identifier ch.railpun.server)"
  if [[ -e "$SE" ]]; then
    REQ="anchor apple generic and identifier \"ch.railpun.app.se\" and certificate leaf[subject.OU] = \"$TEAM\""   # release-mac.sh와 같은 요구
    if codesign --verify --strict -R="$REQ" "$SE" 2>/dev/null; then
      echo "도우미는 이미 같은 팀 서명이라 건너뜀: $SE"
    else
      codesign --force --options runtime --timestamp=none --identifier ch.railpun.app.se --sign "$ID" "$SE" || { echo "도우미 서명에 실패했습니다(멈춤): $SE" >&2; exit 1; }
      codesign --verify --strict -R="$REQ" "$SE" || { echo "도우미가 서명 요구에 맞지 않습니다(멈춤): $SE" >&2; exit 1; }
      echo "도우미도 서명함: $SE (identifier ch.railpun.app.se)"
    fi
  fi
else
  codesign --force --sign - "$OUT" || { echo "ad hoc 서명에 실패했습니다(멈춤)" >&2; exit 1; }
  if [[ "$ID" == "-" ]]; then why="RP_SIGN_ID=- 라서"; else why="Developer ID Application 인증서가 없어"; fi
  echo "$why ad hoc으로 서명했습니다. 빌드마다 화면 기록·손쉬운 사용 허용이 풀립니다."
fi

codesign --verify --strict "$OUT" || { echo "서명 확인에 실패했습니다(멈춤)" >&2; exit 1; }
echo "만듦: $OUT"
