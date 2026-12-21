// Mac 메뉴바 앱 전용 창(WKWebView)으로 보내는 메시지(앱 R-09-R49와 같은 약속). 핸들러 이름은 railpunch.
//  - {type:'reveal', path}: Finder에서 그 파일을 선택해 보여 주기만(W53, 앱 M7c)
//  - {type:'openPair'}: 휴대폰 짝 맺기 창(/?pair=1)을 앱 창으로 연다(W55, 앱 M11)
//  - {type:'pairDone'}: 짝 창에서 휴대폰이 붙음(앱이 창을 닫을지 정함)
//  - {type:'mode', mode:'easy'|'normal'}: 화면 모드(1.4.1). 이지면 메뉴바가 작업 세션 알림을 일 하나로 묶는다(앱 AppMode). 모르는 앱 판은 무시
//  - {type:'raiseSession', id}: 그 세션이 따로 창으로 열려 있으면 앞으로만(없으면 아무것도 안 함, 1.2.0 「있는 세션에 보내기」). 모르는 앱 판은 무시
type Bridge = { postMessage: (m: unknown) => void }
const bridge = (): Bridge | null => {
  if (typeof window === 'undefined') return null
  const w = window as unknown as { railpunchApp?: unknown; webkit?: { messageHandlers?: { railpunch?: Bridge } } }
  return w.railpunchApp && w.webkit?.messageHandlers?.railpunch ? w.webkit.messageHandlers.railpunch : null
}
/** 전용 창 안이라 앱에 메시지를 보낼 수 있나 */
export const inAppWindow = () => !!bridge()
/** 앱에 보낸다. 보냈으면 true(브라우저 탭이면 false) */
export function postApp(m: { type: string; [k: string]: unknown }): boolean {
  const b = bridge()
  if (!b) return false
  b.postMessage(m)
  return true
}
/** 세션 하나만 보는 새 창(W61, /?session=<id>): 전용 창이면 앱 창(앱 M12 openSession), 브라우저면 같은 이름 창이라 다시 누르면 그 창이 앞으로 */
// 첫 실행 둘러보기(T1)에 알림. tourBus.ts와 같은 사건 이름(이 파일은 node 시험이 읽어서 확장자 없는 import를 두지 않는다)
const tour = (act: 'window' | 'pair') => { window.dispatchEvent(new CustomEvent('rp:tour', { detail: act })) }
export function openSessionWindow(id: string) {
  tour('window')
  if (postApp({ type: 'openSession', id })) return
  const w = window.open(`/?session=${encodeURIComponent(id)}`, `rp-session-${id}`)
  w?.focus()
}
/** 「휴대폰 연결」 창 열기: 전용 창이면 앱 창으로, 브라우저면 이름 붙은 탭 하나(이미 열려 있으면 그 탭을 앞으로).
 *  새 짝 번호를 받으면 옛 번호가 바로 무효라, 받는 곳이 둘이 되지 않게 한다(DESIGN 짝 맺기 정리 ③) */
export function openPairWindow() {
  tour('pair')
  if (postApp({ type: 'openPair' })) return
  const w = window.open('/?pair=1', 'rp-pair')
  w?.focus()
}
/** 「있는 세션에 보내기」 뒤(1.2.0): 전용 창이면 그 세션 창이 열려 있을 때만 앞으로. 브라우저는 아무것도 하지 않는다(새 창을 열지 않음) */
export function raiseSessionWindow(id: string) {
  postApp({ type: 'raiseSession', id })
}

/** 엔진룸 설정 새 창(1.4.1 객실 「자세한 설정」, 앱 showSettings → /?settingswin=1). 그 앱 판(railpunchApp.settingsWin)일 때만 보내고 true.
 *  브라우저·옛 앱이면 false — 부른 쪽이 지금 창에서 엔진룸 설정을 연다 */
export function openSettingsWindow(): boolean {
  if (typeof window === 'undefined' || !(window as unknown as { railpunchApp?: { settingsWin?: boolean } }).railpunchApp?.settingsWin) return false
  return postApp({ type: 'openSettings' })
}
/** 이 창이 엔진룸 설정 새 창인가(/?settingswin=1) */
export const wantsSettingsWin = () => typeof location !== 'undefined' && new URLSearchParams(location.search).get('settingswin') === '1'
