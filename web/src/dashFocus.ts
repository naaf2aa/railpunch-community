// 대시보드 「집중」(12/12 DESIGN 「대시보드: 「지금 나를 기다리는 것」 하나에 답한다」)의 칸 나누기. 순수 함수(scripts/dashFocus.test.ts).
// - 확인 필요는 띠에만, 나머지는 세 칸(일하는 중 · 대기[+ 오늘 쉬는 중] · 오늘 끝남) 가운데 하나에만 넣는다(대시보드 안에서 한 번).
// - 「오늘」은 기기 시간 자정 뒤. 셸·원격처럼 상태를 모르는 세션은 집중에 넣지 않고 세지도 않는다(목록과 전체에는 그대로).
import type { Ticket } from './model.ts'
import { stateUnknown } from './reuseTicket.ts'

type T = Pick<Ticket, 'id' | 'status' | 'projectId' | 'createdAt' | 'stateAt' | 'idleAt' | 'doneAt' | 'shellUnknown'>

/** 지금 상태가 된 뒤 지난 시간의 기준 시각(확인 필요 6분). 상태 시각을 모르면 만든 시각 */
export const stateSince = (t: Pick<Ticket, 'status' | 'doneAt' | 'stateAt' | 'idleAt' | 'createdAt'>) => (t.status === 'done' ? t.doneAt : undefined) ?? t.stateAt ?? t.idleAt ?? t.createdAt

/** 기기 시간 자정(그날 0시) */
export function midnightOf(now: number): number {
  const d = new Date(now)
  d.setHours(0, 0, 0, 0)
  return d.getTime()
}

export type FocusCol = 'needs' | 'work' | 'wait' | 'idle' | 'done'

/** 집중에서 이 세션이 들어갈 자리. 들어가지 않으면 null(상태 모름, 오늘 전에 쉬는 중·끝남이 된 세션) */
export function focusCol(t: T, midnight: number): FocusCol | null {
  if (stateUnknown(t)) return null
  switch (t.status) {
    case 'needs': return 'needs'
    case 'running': case 'dispatching': return 'work' // 나누는 중·서브에이전트만 일하는 중도 일하는 중
    case 'queued': return 'wait'
    case 'idle': return stateSince(t) >= midnight ? 'idle' : null
    case 'done': return stateSince(t) >= midnight ? 'done' : null
  }
  return null
}

export interface QuietProject { id: string; /** 그 프로젝트 세션 가운데 마지막으로 상태가 바뀐 시각. 세션이 없으면 없음 */ last?: number }

export interface Focus<X> {
  needs: X[]
  work: X[]
  wait: X[]
  idle: X[]
  done: X[]
  /** 집중에 보일 세션이 하나도 없는 프로젝트(차례는 넘긴 프로젝트 차례) */
  quiet: QuietProject[]
}

/**
 * 집중 칸 나누기. projects: 보이는 프로젝트(사이드바 거르기를 따른 것, 차례 그대로). 기본 프로젝트(dflt)는 세션이 없으면 조용한 프로젝트에도 넣지 않는다.
 * 차례: 확인 필요는 오래 기다린 것 먼저, 일하는 중은 오래 일한 것 먼저, 대기는 먼저 들어온 것 먼저, 쉬는 중·오늘 끝남은 최근 것 먼저.
 */
export function splitFocus<X extends T>(tickets: readonly X[], projects: readonly { id: string; dflt?: boolean }[], now: number,
  /** 프로젝트가 없는 세션(목적지 고르는 중, 원격 세션)도 넣나. 사이드바 프로젝트 거르기가 없을 때만 참 */ orphans = false): Focus<X> {
  const midnight = midnightOf(now)
  const ids = new Set(projects.map((p) => p.id))
  const out: Focus<X> = { needs: [], work: [], wait: [], idle: [], done: [], quiet: [] }
  const seen = new Set<string>() // 집중에 보이는 세션이 있는 프로젝트
  const last = new Map<string, number>()
  for (const t of tickets) {
    if (t.projectId ? !ids.has(t.projectId) : !orphans) continue
    const s = stateSince(t)
    if (t.projectId) last.set(t.projectId, Math.max(last.get(t.projectId) ?? 0, s))
    const c = focusCol(t, midnight)
    if (!c) continue
    out[c].push(t)
    if (t.projectId) seen.add(t.projectId)
  }
  const old = (a: X, b: X) => stateSince(a) - stateSince(b) || a.createdAt - b.createdAt
  const recent = (a: X, b: X) => stateSince(b) - stateSince(a) || b.createdAt - a.createdAt
  out.needs.sort(old)
  out.work.sort(old)
  out.wait.sort((a, b) => a.createdAt - b.createdAt)
  out.idle.sort(recent)
  out.done.sort(recent)
  for (const p of projects) {
    if (seen.has(p.id)) continue
    const l = last.get(p.id)
    if (p.dflt && l === undefined) continue
    out.quiet.push(l === undefined ? { id: p.id } : { id: p.id, last: l })
  }
  return out
}

/** 확인 필요 띠: 셋까지 보이고 나머지는 「N개 더 보기」 */
export const NEEDS_SHOWN = 3
/** 오늘 끝남 칸: 다섯 줄까지, 넘으면 「끝남 모두 보기」 */
export const DONE_SHOWN = 5

/** 대시보드 보기: 집중(기본)·전체. 고른 값은 기기마다 localStorage rp.dashMode */
export type DashMode = 'focus' | 'all'
export const DASH_MODE_KEY = 'rp.dashMode'
export const readDashMode = (v: string | null | undefined): DashMode => (v === 'all' ? 'all' : 'focus')
