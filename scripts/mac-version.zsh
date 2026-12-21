# 배포 메모: 1.4.1.1은 Sparkle 창과 노트에 그대로 보이고 Finder 정보 창에는 1.4.1로 보인다.
# edge/src/notesFormat.ts와 같은 규칙. 첫 세 숫자에는 0도 허용하고 넷째 숫자는 1부터 시작한다.
mac_bundle_version() {
  local part='(0|[1-9][0-9]*)'
  local pattern="^(${part}[.]${part}[.]${part})([.][1-9][0-9]*)?$"
  if [[ "$1" =~ "$pattern" ]]; then
    print -r -- "$match[1]"
  else
    print -u2 '릴리스 번호는 1.4.1 또는 1.4.1.1 형식으로 입력하세요.'
    return 1
  fi
}

latest_note_version() {
  local file version
  {
    print 0.0.0
    for file in "$1"/*.ko.md(N); do
      version=${file:t}
      version=${version%.ko.md}
      if mac_bundle_version "$version" >/dev/null 2>&1; then
        print -r -- "$version"
      fi
    done
  } | sort -t. -k1,1n -k2,2n -k3,3n -k4,4n | tail -1
}
