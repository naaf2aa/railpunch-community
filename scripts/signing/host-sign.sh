#!/usr/bin/env bash
# Windows Authenticode·Linux 분리 서명과 검증. 키·비밀값은 이 스크립트가 읽지 않는다(외부 도구·gpg 에이전트가 다룬다).
#
#   host-sign.sh windows-sign   <railpunch.exe>        외부 서명 도구 호출 뒤 바로 검증
#   host-sign.sh windows-verify <railpunch.exe>
#   host-sign.sh linux-sign     <SHA256SUMS>           <SHA256SUMS>.asc 를 만들고 바로 검증
#   host-sign.sh linux-verify   <SHA256SUMS> [<sig>]
#
# 환경 변수(값은 비밀이 아니다):
#   RAILPUNCH_WINDOWS_SIGN_CMD        실행 파일 경로. 인자 하나(exe 경로)를 받아 그 자리에서 서명한다.
#   RAILPUNCH_WINDOWS_SIGNER_SUBJECT  기대하는 서명 인증서 주체 전체. 서명 인증서의 Subject 행에서만 찾는다.
#   RAILPUNCH_WINDOWS_CAFILE          (선택) osslsigncode 검증용 CA 묶음
#   RAILPUNCH_WINDOWS_TSA_CAFILE      (선택) 타임스탬프 검증용 CA 묶음
#   RAILPUNCH_LINUX_GPG_KEY           서명 키 지문(40자 16진수). gpg 에이전트에 있는 키를 쓴다.
#   RAILPUNCH_LINUX_PUBKEY            검증용 공개 키 파일(gpgv 키링 또는 내보낸 공개 키)
# 하나라도 실패하면 0이 아닌 값으로 끝난다. 미서명으로 통과시키지 않는다.
set -euo pipefail

die() { printf '서명 중단: %s\n' "$*" >&2; exit 1; }
need() { [ -n "${!1:-}" ] || die "$1 이 없습니다"; }
tool() { command -v "$1" >/dev/null 2>&1 || die "$1 이 없습니다"; }

pe_check() { # MZ 머리가 있는 PE 파일인지
  [ -f "$1" ] || die "파일이 없습니다: $1"
  [ "$(head -c 2 "$1")" = "MZ" ] || die "PE 실행 파일이 아닙니다: $1"
}

windows_verify() {
  local exe="$1" outp args
  pe_check "$exe"
  need RAILPUNCH_WINDOWS_SIGNER_SUBJECT
  tool osslsigncode
  args=(verify -in "$exe")
  [ -n "${RAILPUNCH_WINDOWS_CAFILE:-}" ] && args+=(-CAfile "$RAILPUNCH_WINDOWS_CAFILE")
  [ -n "${RAILPUNCH_WINDOWS_TSA_CAFILE:-}" ] && args+=(-TSA-CAfile "$RAILPUNCH_WINDOWS_TSA_CAFILE")
  outp="$(osslsigncode "${args[@]}" 2>&1)" || die "Authenticode 검증 실패: $exe"
  # 타임스탬프 서버와 실행 파일의 검증 결과는 별개다. 발급자·중간 인증서의 주체는 세지 않는다.
  grep -Eq '^[[:space:]]*Signature verification: ok[[:space:]]*$' <<<"$outp" || die "Authenticode 서명 확인 문구가 없습니다: $exe"
  awk '
    BEGIN { expected=ENVIRON["RAILPUNCH_WINDOWS_SIGNER_SUBJECT"]; sub(/^\//,"",expected) }
    /^[[:space:]]*Signer.s certificate:/ { signer=1; next }
    signer && /^[[:space:]]*-+[[:space:]]*$/ { next }
    signer && /^[[:space:]]*Signer #0:[[:space:]]*$/ { next }
    signer && /[^[:space:]]/ {
      if (sub(/^[[:space:]]*Subject:[[:space:]]*\/?/,"") && length(expected) && $0==expected) ok=1
      exit
    }
    END { exit !ok }
  ' <<<"$outp" || die "서명자가 기대와 다릅니다: $exe"
  grep -Eiq '^[[:space:]]*Timestamp Server Signature verification: ok[[:space:]]*$' <<<"$outp" || die "타임스탬프 검증 성공 기록이 없습니다: $exe"
  printf 'Authenticode 확인: %s\n' "$(basename "$exe")" >&2
}

windows_sign() {
  local exe="$1" before after
  pe_check "$exe"
  need RAILPUNCH_WINDOWS_SIGN_CMD
  [ -x "$RAILPUNCH_WINDOWS_SIGN_CMD" ] || die "RAILPUNCH_WINDOWS_SIGN_CMD 가 실행 파일이 아닙니다"
  before="$(shasum -a 256 "$exe" | cut -d' ' -f1)"
  "$RAILPUNCH_WINDOWS_SIGN_CMD" "$exe" || die "외부 서명 도구가 실패했습니다"
  pe_check "$exe"
  after="$(shasum -a 256 "$exe" | cut -d' ' -f1)"
  [ "$before" != "$after" ] || die "서명 도구가 파일을 바꾸지 않았습니다(서명 안 됨)"
  windows_verify "$exe"
}

linux_verify() {
  local file="$1" sig="${2:-$1.asc}" status fpr
  [ -f "$file" ] || die "파일이 없습니다: $file"
  [ -f "$sig" ] || die "서명 파일이 없습니다: $sig"
  need RAILPUNCH_LINUX_PUBKEY
  need RAILPUNCH_LINUX_GPG_KEY
  [ -f "$RAILPUNCH_LINUX_PUBKEY" ] || die "공개 키 파일이 없습니다"
  fpr="$(printf '%s' "$RAILPUNCH_LINUX_GPG_KEY" | tr 'a-f' 'A-F' | tr -d ' ')"
  [[ "$fpr" =~ ^[0-9A-F]{40}$ ]] || die "RAILPUNCH_LINUX_GPG_KEY 는 40자 지문이어야 합니다"
  tool gpgv
  status="$(gpgv --status-fd 1 --keyring "$RAILPUNCH_LINUX_PUBKEY" "$sig" "$file" 2>/dev/null)" \
    || die "분리 서명 검증 실패: $(basename "$file")"
  # VALIDSIG <서명 키 지문> … <주 키 지문>: 둘 중 하나가 기대 지문이어야 한다
  awk -v f="$fpr" '$2=="VALIDSIG" && ($3==f || $NF==f) {ok=1} END{exit !ok}' <<<"$status" \
    || die "서명 키가 기대와 다릅니다: $(basename "$file")"
  printf '분리 서명 확인: %s\n' "$(basename "$sig")" >&2
}

linux_sign() {
  local file="$1" sig="$1.asc" tmp
  [ -f "$file" ] || die "파일이 없습니다: $file"
  need RAILPUNCH_LINUX_GPG_KEY
  tool gpg
  tmp="$sig.new"
  rm -f "$tmp" "$sig"
  gpg --batch --yes --armor --detach-sign --local-user "$RAILPUNCH_LINUX_GPG_KEY" --output "$tmp" "$file" \
    || { rm -f "$tmp"; die "gpg 분리 서명 실패"; }
  ( linux_verify "$file" "$tmp" ) || { rm -f "$tmp"; exit 1; }
  mv -f "$tmp" "$sig"
}

cmd="${1:-}"; shift || true
case "$cmd" in
  windows-sign)   [ $# -eq 1 ] || die "사용: $0 windows-sign <exe>"; windows_sign "$1" ;;
  windows-verify) [ $# -eq 1 ] || die "사용: $0 windows-verify <exe>"; windows_verify "$1" ;;
  linux-sign)     [ $# -eq 1 ] || die "사용: $0 linux-sign <file>"; linux_sign "$1" ;;
  linux-verify)   [ $# -ge 1 ] && [ $# -le 2 ] || die "사용: $0 linux-verify <file> [sig]"; linux_verify "$@" ;;
  *) sed -n '2,15p' "$0" >&2; exit 2 ;;
esac
