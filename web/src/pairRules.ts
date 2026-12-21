// 짝 맺기 정리(1.2.0, DESIGN 「짝 맺기 정리: 낱말·Safari·「휴대폰 연결」 창」). 판정만 모은 순수 파일(node 시험).
import { addHomeKind } from './addHome.ts'

/** 짝 번호는 5분(서버). 창이 열려 있으면 끝나는 순간 새 번호로 바꾼다 */
export const CODE_MS = 5 * 60_000

/** 남은 시간: 끝나는 시각(exp, ms) 기준 막대 비율(1 → 0)·「4:12」·끝났는지. reduce(줄인 움직임)면 10초 단위로 올림 */
export function codeLeft(exp: number, now: number, reduce = false): { frac: number; label: string; over: boolean } {
  let ms = Math.max(0, exp - now)
  if (reduce && ms > 0) ms = Math.ceil(ms / 10_000) * 10_000
  const s = Math.ceil(ms / 1000)
  return { frac: Math.min(1, ms / CODE_MS), label: `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`, over: exp - now <= 0 }
}

/** 서버 답의 발급·끝 시각(ms). 옛 서버(없음)는 받은 시각 + 5분. 탭 사이에서는 issuedAt이 큰 쪽이 새 번호 */
export function codeTimes(p: { issuedAt?: number; expiresAt?: number }, now: number): { at: number; exp: number } {
  const at = typeof p.issuedAt === 'number' && p.issuedAt > 0 ? p.issuedAt : now
  const exp = typeof p.expiresAt === 'number' && p.expiresAt > 0 ? p.expiresAt : at + CODE_MS
  return { at, exp }
}

/** 「다른 Mac 세션도 보기」 체크를 둘 기기: 휴대폰(web·app)만 */
export const viaKind = (kind: string | undefined) => kind === 'web' || kind === 'app'

/** iPhone·iPad 브라우저(홈 화면 앱 아님)면 먼저 홈 화면에 추가하게 한다. 1번 줄은 Safari와 다른 브라우저가 다르다 */
export function homeFirst(ua: string, standalone: boolean): 'ios-safari' | 'ios-other' | null {
  if (standalone) return null
  const k = addHomeKind(ua, false)
  return k === 'ios-safari' || k === 'ios-other' ? k : null
}

/** QR(rtc.html#pair=…)로 짝을 맺은 뒤 갈 앱 주소: rtc.html과 같은 폴더의 ./(railpun.ch·시험 worker·Mac 서버 모두).
 *  찾기 글(?…)과 #pair는 버린다. 부르는 쪽은 location.replace로 가서 뒤로 가기에 #pair 주소가 남지 않게 한다 */
export const appAfterPair = (href: string) => new URL('./', href).href

/** rtc.html을 열었을 때 할 일(1.2.0, 홈 화면 짝 흐름 12/10 실기).
 *  - gate: iPhone 브라우저(홈 화면 앱 아님)에서 QR → 「먼저 홈 화면에 추가」. 주소는 앱(./)으로 바꿔 둔다(홈 화면 아이콘이 앱으로 열리고 짝 번호가 남지 않게)
 *  - pair: #pair로 짝을 맺고 앱으로
 *  - app: 홈 화면 앱(standalone)으로 rtc.html이 열렸는데 Mac 화면이 아님 → 앱으로(이미 짝이 있으면 #pair는 쓰인 번호라 버린다)
 *  - test: 그 밖(Mac 화면 QR·직접 연결 시험 페이지) */
export function rtcEntry(o: { pair: boolean; home: 'ios-safari' | 'ios-other' | null; standalone: boolean; paired: boolean; mac: boolean }): 'gate' | 'pair' | 'app' | 'test' {
  if (o.pair && o.home) return 'gate'
  if (o.standalone && !o.mac && o.paired) return 'app'
  if (o.pair) return 'pair'
  if (o.standalone && !o.mac) return 'app'
  return 'test'
}

/** rtc.html 문서 제목. gate(「먼저 홈 화면에 추가」)에서는 iOS가 이 제목을 홈 화면 이름 후보로 읽으므로 앱 이름만 둔다 */
export const rtcTitle = (entry: 'gate' | 'pair' | 'app' | 'test', testName: string) => (entry === 'gate' ? 'Railpunch' : `Railpunch · ${testName}`)

/** 지문 칸: 모르면 「…」, 둘 다 알아야 [승인]을 켠다 */
export const fpText = (fp: string | undefined | null) => (fp && /^[0-9A-F]{4}-[0-9A-F]{4}$/i.test(fp) ? fp.toUpperCase() : '…')
export const fpBoth = (a: string | undefined | null, b: string | undefined | null) => fpText(a) !== '…' && fpText(b) !== '…'

/** 「123 456」 */
export const shortCode = (s: string) => s.replace(/^(\d{3})(\d{3})$/, '$1 $2')

/** 기기 지문: SPKI DER sha256 바이트의 앞 4바이트 「ABCD-EF01」(iOS 검토·서버 deviceFp와 같은 꼴) */
export function fpOfDigest(d: Uint8Array): string {
  const hex = (a: Uint8Array) => Array.from(a, (v) => v.toString(16).padStart(2, '0')).join('').toUpperCase()
  return `${hex(d.slice(0, 2))}-${hex(d.slice(2, 4))}`
}
/** 서버 deviceFp: 없으면(옛 서버) 계산값 그대로 통과, 있으면 같아야 한다 */
export const deviceFpOk = (mine: string, server: unknown) => !(typeof server === 'string' && server !== '' && server.toUpperCase() !== mine.toUpperCase())

/** 문장 속 컴퓨터 이름(낱말 결정 12/10: 새 문장은 「Mac」을 박지 않고 {machine}으로. Windows 판에서 이 값만 바꾼다) */
export const MACHINE = 'Mac'

/** 짝 기기 5대 제한(1.3.0, 서버 pair-limit). 셈은 Mac끼리 짝(kind mac)을 뺀 기기 전부(승인 대기·종류 모름 포함) */
export const PAIR_LIMIT = 5
export const pairCount = (devices: { kind?: string }[]) => devices.filter((d) => d.kind !== 'mac').length
export const pairFull = (n: number) => n >= PAIR_LIMIT
export const countText = (n: number) => `${n} / ${PAIR_LIMIT}`

/** 오래 안 쓴 짝 기기(DESIGN 「오래 안 쓴 짝 기기」): 마지막 연결이 STALE_DAYS일 넘게 지났다. 연결한 적이 없으면 짝 맺은 날로 잰다.
 *  지금 연결된 기기(목록 응답 online)는 아니다(lastSeen은 연결을 새로 받을 때만 바뀐다). 승인 기다림·다루는 Mac은 세지 않고, 날짜를 모르면 아니다 */
export const STALE_DAYS = 30
export function staleDevice(d: { kind?: string; pending?: boolean; pairedAt?: string; lastSeen?: string }, now: number, online = false, days = STALE_DAYS): boolean {
  if (online || d.pending || d.kind === 'mac') return false
  const at = (s?: string) => (s && !s.startsWith('0001') ? Date.parse(s) : NaN)
  const t = Number.isFinite(at(d.lastSeen)) ? at(d.lastSeen) : at(d.pairedAt)
  return Number.isFinite(t) && now - t > days * 86_400_000
}
