// 대기 메시지 「왜 지금 안 들어가나」 판정(검토, 12/18 사용자 보고 「권한 창이 없는데 있다고 함」).
// 메시지의 reason(typing·waiting)은 서버가 자동 전달을 미룬 그때의 까닭이다(server/main.go holdReason).
// waiting에는 권한 창뿐 아니라 첫 지시문 전, 붙여넣는 사이 상태 바뀜, 숨은 승인 대기도 섞인다.
// 그래서 「권한 창」·「질문」·「확인 화면」·「치던 글」은 지금 세션 상태로만 말하고, 지난 reason은 「앞서 미뤄짐」으로만 쓴다.
// 서버는 보내기를 누를 때 다시 검사하므로 이 판정은 안내만 바꾼다(전송 순서·입력 보호는 그대로).
import type { Key } from './i18n/core'

/** 지금 세션 입력을 막는 것. null이면 지금은 막힌 것이 보이지 않는다 */
export type LiveGate = 'typing' | 'permission' | 'question' | 'screen'
/** 카드 안내: 지금 막는 것, 또는 앞서 미뤄졌던 자동 전달(held) */
export type PendGate = LiveGate | 'held'

type NeedKind = 'permission' | 'dispatch' | 'dispatchConfirm' | 'question' | 'trust' | 'hooks' | 'decide' | string
export type GateTicket = { typing?: boolean; status?: string; need?: { kind: NeedKind }; hooksTrust?: boolean }
export type GateMsg = { reason?: string; auto?: boolean }

/** 지금 상태만 본다. 열린 질문(railpunch_ask, need 없음)과 Railpunch 자체 카드(dispatch)는 터미널 입력을 막지 않는다 */
export function liveGate(t: GateTicket): LiveGate | null {
  if (t.typing) return 'typing'
  if (t.hooksTrust) return 'screen' // Codex 훅 신뢰 화면(서버 state waiting + wait.kind hooks)
  if (t.status !== 'needs' || !t.need) return null
  switch (t.need.kind) {
    case 'permission': case 'decide': return 'permission'
    case 'trust': case 'hooks': return 'screen'
    case 'dispatch': case 'dispatchConfirm': return null
    default: return 'question' // question·수동 대기·원격 입력 기다림
  }
}

/** 카드 미리 안내. 지금 막는 것이 먼저, 없으면 자동 전달이 앞서 미뤄졌던 것만 held */
export function pendGate(t: GateTicket, m: GateMsg): PendGate | null {
  const g = liveGate(t)
  if (g) return g
  return m.auto && (m.reason === 'waiting' || m.reason === 'typing') ? 'held' : null
}

/** 미리 안내 문구 키(detail.*) */
export const pendGateHintKey = (g: PendGate | null): Key | null =>
  g === 'typing' ? 'detail.hintTyping' : g === 'permission' ? 'detail.hintWaiting' : g === 'question' ? 'detail.hintQuestion'
    : g === 'screen' ? 'detail.hintScreen' : g === 'held' ? 'detail.hintHeld' : null

/** 보내기 거절(409) 안내. 서버 reason typing이면 서버 문구와 「입력창으로」, waiting이면 지금 상태로 다시 말한다.
 *  t가 없으면(메시지함처럼 세션 상태를 모름) waiting은 「잠시 입력을 받지 않음」으로만 말한다. */
export function sendErrView(e: { message: string; status?: number; reason?: string }, t?: GateTicket):
  { key: Key | null; text: string; typing: boolean } {
  if (e.reason === 'typing' || (e.status === 409 && !e.reason)) return { key: null, text: e.message, typing: true }
  if (e.reason === 'waiting') {
    const g = t ? liveGate(t) : null
    if (g === 'typing') return { key: null, text: e.message, typing: true }
    const key: Key = g === 'permission' ? 'detail.errPermission' : g === 'question' ? 'detail.errQuestion' : g === 'screen' ? 'detail.errScreen' : 'detail.errHeld'
    return { key, text: e.message, typing: false }
  }
  return { key: null, text: e.message, typing: false }
}
