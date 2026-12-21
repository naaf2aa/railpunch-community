// 이 Mac 세션 목록 받기(1.2.1 휴대폰 세션 목록 줄이기 ②③, 설계 설계 문서).
// GET /api/sessions?lite=1&v=<지난 v>: 판이 같으면 {same:true,v}, 다르면 {v,sessions}.
// 예전 서버는 lite를 모른다: v를 주면 {v,sessions}(전체 모양), v가 비면 배열. 세 모양을 모두 받는다.
import type { LiveSession } from './live'

export interface SessList { v: string; sessions: LiveSession[] }

/** 응답을 읽어 지금 목록을 돌려준다. same이면 지난 목록(prev)을 그대로 쓴다.
 *  same인데 지난 목록이 없거나 모양을 모르면 null(부르는 쪽은 이번 차례를 건너뛰고, 다음에 빈 v로 다시 받는다) */
export function readList(body: unknown, prev: SessList | null): SessList | null {
  if (Array.isArray(body)) return { v: '', sessions: body as LiveSession[] }
  if (!body || typeof body !== 'object') return null
  const b = body as { same?: unknown; v?: unknown; sessions?: unknown }
  const v = typeof b.v === 'string' ? b.v : ''
  if (b.same === true) return prev && prev.v !== '' && prev.v === v ? prev : null
  return Array.isArray(b.sessions) ? { v, sessions: b.sessions as LiveSession[] } : null
}

/** 다음에 보낼 v: 지난 목록이 있으면 그 v, 없으면 빈 v(처음·same 실패 뒤) */
export const nextV = (prev: SessList | null) => prev?.v ?? ''

/** 이 Mac 목록 폴링 간격(1.5초 → 3초). 화면이 숨으면 부르지 않고, 다시 보이면 바로 한 번 부른다 */
export const LIST_POLL_MS = 3000
