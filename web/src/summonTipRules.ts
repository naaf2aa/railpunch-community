// ⌥Space 처음 안내 카드(DESIGN ui34, 1.4.0 일반 기능)의 조건·끝냄 기록·키 읽기 이름.
// - 끝냄은 Mac 서버 설정 /api/system/prefs summonTip {done}. 되돌리기는 없다(done:true만 보냄)
// - GET에 summonTip 칸이 없으면 이 칸을 모르는 옛 서버라 띄우지 않고 PATCH도 하지 않는다(옛 서버는 모르는 칸을 무시하고 200)
// - 부르기 창(#/summon)이 처음 보이면(rpSummon.shown) 그쪽에서 끝냄을 적고, 같은 출처 localStorage 표시로 전용 창의 카드를 닫는다

import { useEffect, useState } from 'react'

/** 부르기 창이 끝냄을 적었다는 이 Mac 표시(storage 이벤트로 전용 창 카드가 닫힌다). 근거는 서버 값이고 이것은 신호일 뿐 */
export const SUMMON_TIP_SEEN = 'rp.summonTipSeen'

export interface TipGate {
  /** Mac 앱 전용 창(WKWebView)인가 */
  app: boolean
  /** window.rpHotkey: 옛 앱은 undefined, 끄기·등록 실패는 '' */
  hotkey: string | undefined
  /** 서버 summonTip.done. undefined = 아직 못 읽음 또는 옛 서버(칸 없음) */
  done: boolean | undefined
  /** 이 창에서 새 요청을 보내 세션이 생겼나 */
  sent: boolean
  /** 둘러보기·설치 도우미·환영·요청 창·업데이트 카드 중 하나라도 떠 있나(한 번에 카드 하나, 업데이트 카드가 먼저) */
  busy: boolean
}

/** 카드를 띄울 때인가: 앱 창 + 단축키 등록됨 + 서버가 칸을 알고 아직 안 끝냄 + 새 요청을 보낸 뒤 + 다른 것이 떠 있지 않음 */
export const wantSummonTip = (g: TipGate) => g.app && !!g.hotkey && g.done === false && g.sent && !g.busy

/** 키 칩 읽기 이름: 기호 대신 키 이름(⌥Space → 「Option Space」) */
const KEY_NAMES: Record<string, string> = { '⌥': 'Option', '⌃': 'Control', '⇧': 'Shift', '⌘': 'Command' }
export const hotkeySpoken = (k: string) => {
  const out: string[] = []
  let rest = ''
  for (const ch of k) {
    if (KEY_NAMES[ch]) { if (rest) { out.push(rest); rest = '' } out.push(KEY_NAMES[ch]) } else rest += ch
  }
  if (rest) out.push(rest)
  return out.join(' ')
}

/** 메뉴바 앱이 넣는 지금 단축키 그대로(옛 앱 = undefined, 브라우저 = undefined). 바뀌면 앱이 'railpunchapp' 이벤트를 보낸다 */
export function useRawHotkey(): string | undefined {
  const read = () => (window as unknown as { rpHotkey?: string }).rpHotkey
  const [k, setK] = useState(read)
  useEffect(() => { const f = () => setK(read()); window.addEventListener('railpunchapp', f); return () => window.removeEventListener('railpunchapp', f) }, [])
  return k
}
