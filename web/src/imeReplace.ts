// Korean input regression fixture.
// macOS 27 WebKit 2SetKorean은 조합 이벤트 없이 새 음절 첫 자모를 insertText("ㅇ")로 넣고,
// 이어지는 자모는 입력칸 끝 글자를 insertReplacementText("아"→"안")로 바꾼다. xterm은 insertText만 셸에 보내고
// 바꿔치기는 무시해 「ㅇㄴㅎ세요」가 갔다. 바꿔치기는 \x7f(지우기)로 옛 글자를 지우고 새 글자를 보낸다.
// 셸이 \x7f 하나로 한 글자를 지우려면 UTF-8 로캘이어야 한다(Railpunch 세션은 LANG=ko_KR.UTF-8. LC_ALL=C면 바이트 단위로 지워 깨진다).
export class ReplaceTracker {
  /** 입력칸 글자로 셸에 보낸 것 중, 그 뒤 커서가 움직이지 않은 끝부분 */
  tail = ''
  /** 방금 입력칸에 들어간 insertText 글자(xterm이 곧 보낸다) */
  private expect = ''

  /** insertText(조합 아님)가 입력칸에 들어감: xterm이 그 글자를 보낼 것이다 */
  inserted(data: string) { this.expect = data }

  /** 셸로 나가는 xterm 데이터를 본다: 방금 넣은 글자면 tail에 붙이고, 그 밖(화살표·Ctrl·Enter·붙여넣기 등)이면 tail을 비운다 */
  sent(d: string) {
    if (this.expect && d === this.expect) this.tail += d
    else this.tail = ''
    this.expect = ''
  }

  /** 입력칸 끝이 before에서 after로 바뀜: 셸에 보낼 것.
   *  바뀐 옛 글자가 tail 끝일 때만 지운다. 아니면(커서가 움직였거나 우리가 보낸 글자가 아님) 지우지 않고 새 글자만 보낸다 */
  replaced(before: string, after: string): string {
    this.expect = ''
    const a = Array.from(before), b = Array.from(after)
    let i = 0
    while (i < a.length && i < b.length && a[i] === b[i]) i++
    const gone = a.slice(i).join(''), added = b.slice(i).join('')
    if (!gone && !added) return ''
    if (gone && this.tail.endsWith(gone)) {
      this.tail = this.tail.slice(0, this.tail.length - gone.length) + added
      return '\x7f'.repeat(a.length - i) + added
    }
    this.tail = added
    return added
  }
}
