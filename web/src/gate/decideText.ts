// 중대 결정 글 풀기(브라우저 API 없음, node 시험이 그대로 읽는다)
/** 서버 text 「R-xx · 규칙 · 도구: 명령」에서 머리를 떼어 도구·명령으로(⑦이 tool 칸을 내면 그 값을 쓴다, 검토 nit) */
export function decideParts(need: { question: string; tool?: string; cmd?: string }): { tool: string; cmd: string } {
  if (need.cmd) return { tool: need.tool ?? '', cmd: need.cmd }
  const m = /^[^\n]*? · [^\n]*? · ([^:\n]+): ?/.exec(need.question)
  return { tool: need.tool || (m ? m[1].trim() : ''), cmd: m ? need.question.slice(m[0].length).replace(/^ /, '') : need.question }
}
/** 키 지문 앞 16자리를 4자리씩(DESIGN: 메뉴바 줄과 같은 꼴로 나란히 맞춰 본다) */
export const fp16 = (ref: string) => ref.replace(/^mackey:/, '').replace(/^SHA256:/i, '').replace(/[^0-9A-Za-z+/]/g, '').slice(0, 16).replace(/(.{4})(?=.)/g, '$1 ')
/** 결정 시트 display(⑦ 서명 값) 「중대 결정 · del,force ⏎ <1줄> ⏎ <2줄> ⏎ <3줄>」 → 첫 줄(규칙 id를 이름으로)과 명령 줄들 */
export function decideDisplay(display: string, ruleName: (id: string) => string): { head: string; lines: string[] } {
  const [first, ...lines] = display.split(' ⏎ ')
  const m = /^(.*?) · ([\w,-]+)$/.exec(first ?? '')
  const head = m ? `${m[1]} · ${m[2].split(',').filter(Boolean).map(ruleName).join(', ')}` : first ?? ''
  return { head, lines }
}

type Paths = { phone: boolean; mac: string }
type TouchReq = { seq: number; why?: string }
/** 같은 결정(reqId)의 카드에서 화면이 따라 바뀌어야 하는 칸이 같은가: 허용 길(paths)·한 줄 안내(note)·Touch ID 창 요청(touch) */
export function decideSame(a: { note?: string; paths?: Paths; touch?: TouchReq }, b: { note?: string; paths?: Paths; touch?: TouchReq }): boolean {
  return (a.note ?? '') === (b.note ?? '')
    && (a.paths?.phone ?? null) === (b.paths?.phone ?? null) && (a.paths?.mac ?? null) === (b.paths?.mac ?? null)
    && (a.touch?.seq ?? 0) === (b.touch?.seq ?? 0) && (a.touch?.why ?? '') === (b.touch?.why ?? '')
}

/** Mac 화면 [Touch ID로 허용] 단추 상태(12/11). 단추는 메뉴바에 Touch ID 창을 띄우라는 요청일 뿐, 허용은 메뉴바 서명만.
 *  - hide: 휴대폰(본인 확인 뒤 허용이 따로 있음)·너무 긴 명령(허용 불가)·옛 서버(paths 없음 = touch 경로도 없음)
 *  - off: 허용 길(paths.mac)이 ok가 아님(nobar·pending·none) → 꺼짐, 툴팁은 카드 안내와 같은 까닭
 *  - wait: 누른 뒤 서버 응답 전(sent) 또는 서버 요청이 열려 있음(touch, why 없음) → 「Mac에서 Touch ID를 대 주세요」
 *  - ready: 누를 수 있음. again은 앞 요청이 취소·실패·시간 초과로 끝났을 때 그 까닭(다시 누를 수 있음) */
export type TouchView = { s: 'hide' } | { s: 'off'; why: string } | { s: 'wait' } | { s: 'ready'; again?: 'cancel' | 'fail' | 'timeout' }
export function touchView(need: { tooLong?: boolean; paths?: Paths; touch?: TouchReq }, phone: boolean, sent: number | null): TouchView {
  if (phone || need.tooLong || !need.paths) return { s: 'hide' }
  if (need.paths.mac !== 'ok') return { s: 'off', why: need.paths.mac }
  const t = need.touch
  if (t && !t.why) return { s: 'wait' }
  // 눌러서 보낸 뒤 서버 Wait가 아직 안 옴(sent = 누를 때 본 요청 번호): 그보다 새 요청이 보이기 전까지는 기다림
  if (sent !== null && (t?.seq ?? 0) <= sent) return { s: 'wait' }
  const w = t?.why
  return w === 'cancel' || w === 'fail' || w === 'timeout' ? { s: 'ready', again: w } : { s: 'ready' }
}

/** Mac 화면이 Touch ID 창을 저절로 띄울지(12/11 사용자 요청, 검토 개발총괄). 띄우기도 [Touch ID로 허용]과 같은 「창 요청」일 뿐, 허용은 메뉴바 서명만.
 *  - 이 Mac 화면만(phone 아님), 허용 가능한 명령(tooLong 아님), 허용 길 paths.mac === 'ok'
 *  - 창이 보이고(visibilityState visible) 초점이 있음(document.hasFocus), 그리고 초점 자리(place)가 다른 데서 글을 치던 중이 아님:
 *    here(이 세션 작업 칸)·none(초점 없음·목록 단추 등 글을 치지 않는 곳)이면 됨, edit(다른 입력칸)·other(나눠 보기의 다른 세션 작업 칸)면 띄우지 않음
 *    — Touch ID가 없을 때 뜨는 Mac 로그인 암호 창이 치던 키를 가져가지 않게. 「확인 필요」로 들어오면 초점이 목록 단추(none)라 띄운다
 *  - 이번에 세션 화면을 연 동안(카드 한 번 마운트) 아직 띄우지 않았음(fired) — 단추를 눌렀어도 띄운 것으로 친다
 *  - 그 결정에 열린 요청이 없음(touch가 있고 why가 없으면 열림)
 *  - 이번에 연 뒤로 누구도(다른 탭·창 포함) 새 요청을 내지 않았음: touch.seq ≤ baseSeq(연 순간 본 번호).
 *    그래서 취소·실패·시간 초과 뒤에는 다시 띄우지 않고, 세션을 나갔다 다시 들어오면(새 마운트, baseSeq = 지금 번호) 한 번 더 된다 */
/** 지금 초점 자리: here 이 세션 작업 칸 안 · edit 그 밖의 입력칸(input·textarea·select·contenteditable) · other 다른 세션 작업 칸 안 · none 그 밖 */
export type FocusPlace = 'here' | 'edit' | 'other' | 'none'
/** 초점 자리 가르기(DOM 없이 시험할 수 있게 판정만): inHere·inOtherWork·editable은 부르는 쪽이 DOM에서 잰 값 */
export function focusPlace(inHere: boolean, inOtherWork: boolean, editable: boolean): FocusPlace {
  if (inHere) return 'here'
  if (inOtherWork) return 'other'
  return editable ? 'edit' : 'none'
}
export type AutoTouchIn = {
  phone: boolean
  need: { tooLong?: boolean; paths?: Paths; touch?: TouchReq }
  visible: boolean
  focused: boolean
  place: FocusPlace
  fired: boolean
  baseSeq: number
}
export function autoTouch(a: AutoTouchIn): boolean {
  if (a.phone || a.need.tooLong || a.need.paths?.mac !== 'ok') return false
  if (!a.visible || !a.focused || a.fired || a.place === 'edit' || a.place === 'other') return false
  const t = a.need.touch
  if (t && !t.why) return false
  return (t?.seq ?? 0) <= a.baseSeq
}

/** 큰 카드 한 줄 요약: 첫 빈칸 아닌 줄(앞뒤 빈칸 정리), 120자에서 「…」, 뒤에 줄이 더 있으면 「 …」 */
export function cmdSummary(cmd: string, n = 120): string {
  const lines = cmd.split('\n')
  const i = lines.findIndex((l) => l.trim())
  if (i < 0) return ''
  let s = lines[i].trim()
  const more = lines.slice(i + 1).some((l) => l.trim())
  if ([...s].length > n) s = [...s].slice(0, n - 1).join('') + '…'
  else if (more) s += ' …'
  return s
}

/** 큰 카드 「허용 길」 줄들(i18n 키 이름만, 브라우저 API 없음). Mac 줄 하나 + 휴대폰 줄 하나. 옛 서버(paths 없음)는 빈 목록 */
export function pathKeys(paths: Paths | undefined): string[] {
  if (!paths) return []
  const mac = paths.mac === 'ok' ? 'gate.decidePathMacOk' : paths.mac === 'nobar' ? 'gate.decideMacNoBar' : paths.mac === 'pending' ? 'gate.decideMacPending' : 'gate.decideMacNone'
  return [mac, paths.phone ? 'gate.decidePathPhoneOn' : 'gate.decidePathPhoneOff']
}
