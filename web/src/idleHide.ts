import type { Ticket } from './model.ts'
import { stateUnknown } from './reuseTicket.ts'

// 쉬는 중 숨기기(DESIGN 「### 쉬는 중 숨기기」): 「쉬는 중」 칩 옆 눈 단추 하나. 숨기는 것은 상태지 세션이 아니다.
// - 「쉬는 중」 칩을 고르면 단추와 상관없이 다 보인다(App이 hide를 null로 넘김).
// - 상태를 알 수 없는 셸·원격 세션, Codex 훅 다시 믿기 줄(hooksTrust)은 숨기지 않는다.
// - 지금 연 세션(keep)은 쉬는 중이 되어도 남는다. 고르기 모드 동안 고른 세션도 keep에 넣는다(③).

export interface IdleHide {
  on: boolean
  /** 숨기지 않을 세션 id: 지금 연 세션(목록 tk--sel·휴대폰 세션 화면·아래 칸), 고르기 모드에서 고른 세션 */
  keep: ReadonlySet<string>
}

/**
 * 이 줄을 숨기나. settled는 목록의 자리 잡은 상태(stableOrder, 3초 규칙)다.
 * 지금 상태와 자리 잡은 상태가 모두 쉬는 중일 때만 숨겨서, 쉬는 중이 될 때는 묶음 이동처럼 천천히 숨고
 * 확인 필요·일하는 중·대기가 되면 바로 다시 보인다.
 */
export function idleHidden(t: Pick<Ticket, 'id' | 'status' | 'shellUnknown' | 'hooksTrust'>, hide: IdleHide | null | undefined, settled: Ticket['status'] = t.status): boolean {
  if (!hide?.on || t.status !== 'idle' || settled !== 'idle') return false
  if (stateUnknown(t) || t.hooksTrust) return false
  return !hide.keep.has(t.id)
}

/**
 * 「전체」 칩 숫자: 「전체」를 눌렀을 때 보일 수. 지금 고른 칩과 상관없이 눈 단추 상태로 판정한다
 * (「쉬는 중」 칩을 고른 동안에도 숫자가 커지지 않게, 감사).
 */
export function allShownCount(ts: readonly Pick<Ticket, 'id' | 'status' | 'shellUnknown' | 'hooksTrust'>[], on: boolean, keep: ReadonlySet<string>): number {
  const hide: IdleHide = { on, keep }
  return ts.filter((t) => !idleHidden(t, hide)).length
}
