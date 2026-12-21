// 짝 맺은 기기 한 줄 정보(「휴대폰 연결」 창 목록과 설정 「기기」 탭 「본인 확인」 칸(ui22)이 같은 말을 쓴다, DESIGN 304·450)
import type { RtcDevice } from './live'
import { locale, t } from './i18n/core'

/** 어디서 짝을 맺었나(W55b): iOS 앱 / app.railpun.ch / 옛 주소(origin 없음·railpun.ch) / 그 밖의 주소 */
export function whereFrom(d: RtcDevice): string {
  if (d.kind === 'app') return t('pairWindow.fromIosApp')
  const o = (d.origin ?? '').replace(/^https?:\/\//, '')
  if (o === 'app.railpun.ch') return 'app.railpun.ch'
  if (!o || o === 'railpun.ch') return t('pairWindow.fromOld')
  return o
}
export const day = (s?: string) => (s && !s.startsWith('0001') ? new Date(s).toLocaleDateString(locale(), { month: 'short', day: 'numeric' }) : '')
export const seenAt = (d: RtcDevice) => (d.lastSeen && !d.lastSeen.startsWith('0001') ? Date.parse(d.lastSeen) : 0)
// ---- 1.3.0 짝 기기 줄(DESIGN 「짝 기기 줄」): 자동 설명·보일 이름·아이콘·시험 주소·지문 끝 4자리 ----
const OS_NAME: Record<string, string> = { iOS: 'iPhone', iPadOS: 'iPad', Android: 'Android', macOS: 'Mac', Windows: 'Windows', Linux: 'Linux', ChromeOS: 'ChromeOS' }
const BROWSERS = new Set(['Safari', 'Chrome', 'Firefox', 'Edge', 'Samsung Internet'])
/** 「<OS> · <브라우저>[ 홈 화면 앱]」, iOS 앱은 「iPhone · Railpunch 앱」. 값이 없는 옛 웹 기록은 빈 값(이름을 그대로 씀) */
export function autoDesc(d: RtcDevice): string {
  if (d.kind === 'app') return `${d.client?.os ? OS_NAME[d.client.os] ?? d.name : d.name} · ${t('pairRow.iosApp')}`
  const c = d.client
  if (!c?.os && !c?.browser) return ''
  const os = c.os ? OS_NAME[c.os] ?? '' : ''
  const br = c.browser && BROWSERS.has(c.browser) ? c.browser : t('pairRow.browser')
  const b = c.home ? `${br} ${t('pairRow.homeApp')}` : br
  return os ? `${os} · ${b}` : b
}
/** 보일 이름: 바꾼 이름 → 자동 설명 → 짝 맺을 때 받은 이름 */
export const devName = (d: RtcDevice) => d.label || autoDesc(d) || d.name
export type DevIcon = 'phone' | 'tablet' | 'desktop'
export function devIcon(d: RtcDevice): DevIcon {
  const os = d.client?.os
  if (os === 'iPadOS' || (!os && d.name === 'iPad')) return 'tablet'
  if (os === 'macOS' || os === 'Windows' || os === 'Linux' || os === 'ChromeOS') return 'desktop'
  if (!os && d.kind !== 'app' && !/^(iPhone|iPad|Android)$/.test(d.name)) return 'desktop'
  return 'phone'
}
/** 시험 주소면 그 호스트(「rp-test-x7.workers.dev」), 아니면 빈 값 */
export const testHost = (d: RtcDevice) => (d.testOrigin && d.kind !== 'app' ? (d.origin ?? '').replace(/^https?:\/\//, '').replace(/\/.*$/, '') : '')
/** 둘째 줄의 마디: [자동 설명(이름을 바꿨을 때만)] · 날짜 짝 맺음 · 마지막 연결(연결 중이면 지금 연결됨). 지문은 따로(Mono). 시험 주소는 그 위 따로 한 줄 */
export function devParts(d: RtcDevice, online = false): string[] {
  const auto = autoDesc(d)
  const on = day(d.pairedAt) ? t('pairWindow.pairedOn', { v: day(d.pairedAt) }) : ''
  // 연결 중이면 「마지막 연결 <시각>」 대신 「지금 연결됨」(lastSeen은 새 연결 때만 바뀐다, DESIGN 「오래 안 쓴 짝 기기」)
  const seen = online ? t('pairRow.nowOnline') : seenAt(d) ? t('pairWindow.lastSeen', { v: new Date(seenAt(d)).toLocaleString(locale(), { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }) }) : t('pairWindow.never')
  return [d.label && auto && auto !== d.label ? auto : '', on, seen].filter(Boolean)
}
/** 지문 끝 4자리(「ABCD-EF01」 → 「EF01」) */
export const fpTail = (fp?: string) => (fp ? fp.replace(/[^0-9A-Za-z]/g, '').slice(-4).toUpperCase() : '')
/** 이름에 쓸 수 없는 글자: 제어·양방향(서버 bad-label과 같은 뜻) */
export const badLabel = (s: string) => /[\u0000-\u001f\u007f-\u009f؜‎‏‪-‮⁦-⁩]/.test(s)
