// 재부팅·서버 재시작 뒤 끊긴 세션의 복구 안내 규칙(서버 recover_session.go 계약). 화면(Recover.tsx)과 시험이 함께 쓴다.
// 복구는 호스트 소유자(직접 연결)가 눌렀을 때만 하고, 끊기기 전 명령과 못 보낸 입력은 다시 실행하지 않는다.
import type { Ticket } from './model'

type Info = { recover?: string; recoverMode?: string; recoverWhy?: string }

export function recoverOf(s: Info): Ticket['recover'] {
  if (s.recover !== 'reconnecting' && s.recover !== 'unreachable' && s.recover !== 'gone') return undefined
  const mode = s.recoverMode === 'agent' || s.recoverMode === 'shell' || s.recoverMode === 'none' ? s.recoverMode : undefined
  return { state: s.recover, mode, why: s.recoverWhy || undefined }
}
export const recoverKey = (r?: Ticket['recover']) => (r ? `${r.state}|${r.mode ?? ''}|${r.why ?? ''}` : '')

export type RecoverView =
  | { kind: 'hidden' }
  | { kind: 'via' } // 다른 Mac·휴대폰 경유: 상태만 보인다(서버가 복구 POST를 막음)
  | { kind: 'reconnecting' | 'unreachable' }
  | { kind: 'agent' | 'shell'; can: true }
  | { kind: 'none'; why: 'remote' | 'no-conversation' }

/** 끝난 세션(ended: 사람이 끝냄)·살아 있는 세션은 안내하지 않는다 */
export function recoverView(r: Ticket['recover'], opt: { via: boolean; ended?: boolean; done: boolean }): RecoverView {
  if (!r || opt.ended || !opt.done) return { kind: 'hidden' }
  if (opt.via) return { kind: 'via' }
  if (r.state === 'reconnecting') return { kind: 'reconnecting' }
  if (r.state === 'unreachable') return { kind: 'unreachable' }
  if (r.mode === 'agent' || r.mode === 'shell') return { kind: r.mode, can: true }
  return { kind: 'none', why: r.why === 'remote' ? 'remote' : 'no-conversation' }
}

/** 서버 오류 코드 → 사전 키(recover.err.*). 모르는 코드는 서버 문장을 그대로 보인다 */
const KNOWN = new Set(['not-found', 'not-recoverable', 'busy', 'holder-unreachable', 'no-conversation', 'remote', 'no-dir', 'project-deleted', 'start-failed'])
export const recoverErrKey = (code?: string) => (code && KNOWN.has(code) ? `recover.err.${code}` : null)

/** 복구 성공: 같은 id가 exited=false로 돌아오면(복구 안내를 보이던 done 티켓만) 살아 있는 바탕 티켓을 준다. 명시 종료·안내 없던 done은 null */
export function reviveBase(s: { exited?: boolean; ended?: boolean; state?: string }, t: Ticket, shell: boolean): Ticket | null {
  if (t.status !== 'done' || !t.recover || s.exited || s.ended) return null
  const sh = shell && !s.state
  return { ...t, status: sh ? 'idle' : 'running', shellUnknown: sh || undefined, doneAt: undefined, endReason: undefined, ended: undefined, need: undefined }
}
