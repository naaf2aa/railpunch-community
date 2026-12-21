// 목록 재정렬을 사람 손에 맞추기(W21·W21b, 앱과 같은 규칙, 기획·디자인 12/5).
// 세션이 일하는 중↔쉬는 중을 자주 오가면 목록이 계속 다시 정렬되어, 누르는 순간 손가락 아래로 들어온
// 다른 카드나 다른 카드의 허용 단추가 눌린다. 그래서:
//  - 상태 묶음을 옮기는 것은 새 상태가 3초 이어진 뒤(확인 필요로 바뀐 것은 바로). 구멍 색은 카드가 바로 바꾼다
//  - 포인터가 목록 위에 있거나 누르는 중·스크롤 중과 그 뒤 1초는 순서를 얼린다.
//    얼린 동안에는 목록에서 빠진 카드도 자리에 남겨 아래 카드가 올라오지 않게 한다(W21b)
//  - 빠른 답 단추는 직전 0.3초 안에 카드가 움직였으면 무시한다(recentlyMoved). 끝에 새로 붙는 것은 움직임이 아니다
import { useEffect, useRef, useState, type RefObject } from 'react'
import type { Ticket } from './model'
import { stateUnknown } from './reuseTicket.ts'

const SETTLE = 3000
const THAW = 1000
const MOVED = 300

type Status = Ticket['status']
const RANK: Record<Status, number> = { needs: 0, dispatching: 1, running: 1, queued: 2, idle: 3, done: 4 }
// 상태를 알 수 없는 셸은 끝나지 않은 묶음 맨 끝(끝남 앞, 끝남은 접히는 묶음이라 그 아래면 안 보인다)
// 상태를 모르는 세션은 쉬는 중 뒤·끝남 앞. 원격 세션(1.3.0) 「원격」 묶음은 「셸」 묶음 바로 앞(DESIGN 「상태 알 수 없음」)
const rank = (t: Ticket, s: Status) => (stateUnknown({ shellUnknown: t.shellUnknown, status: s }) ? (t.remote ? 3.4 : 3.5) : RANK[s])

export interface Eff { status: Status; seen: Status; since: number }
export interface Stable { t: Ticket; status: Status }

/** 상태 묶음에 쓸 「자리 잡은 상태」. 새 상태가 3초 이어져야 바뀐다(확인 필요는 바로). */
export function settle(tickets: Ticket[], prev: Map<string, Eff>, now: number): { eff: Map<string, Eff>; wake: number | null } {
  const eff = new Map<string, Eff>()
  let wake: number | null = null
  for (const t of tickets) {
    const p = prev.get(t.id)
    if (!p) { eff.set(t.id, { status: t.status, seen: t.status, since: now }); continue }
    const since = p.seen === t.status ? p.since : now // 새 상태를 처음 본 때
    let status = p.status
    if (t.status !== p.status) {
      if (t.status === 'needs' || now - since >= SETTLE) status = t.status
      else wake = Math.min(wake ?? Infinity, since + SETTLE)
    }
    eff.set(t.id, { status, seen: t.status, since })
  }
  return { eff, wake }
}

/** 얼린 동안: 예전 순서 그대로, 빠진 것도 예전 모습으로 자리에 남기고, 새것은 끝에. 안 얼렸으면 받은 순서. */
export function freezeOrder<T>(items: T[], id: (x: T) => string, prev: { ids: string[]; last: Map<string, T> }, frozen: boolean): T[] {
  if (!frozen) return items
  const now = new Map(items.map((x) => [id(x), x]))
  const out: T[] = []
  const seen = new Set<string>() // 같은 id는 화면에 한 번만(W41 ①)
  for (const k of prev.ids) { const x = now.get(k) ?? prev.last.get(k); if (x !== undefined && !seen.has(k)) { seen.add(k); out.push(x) } }
  for (const x of items) if (!seen.has(id(x))) { seen.add(id(x)); out.push(x) }
  return out
}

/** 순서가 「움직였나」: 예전에 있던 것끼리의 순서가 바뀌었거나 빠진 것이 있으면. 끝에 붙은 새것만으로는 아니다. */
export function moved(prevIds: string[], ids: string[]): boolean {
  const had = new Set(prevIds)
  const kept = ids.filter((k) => had.has(k))
  return kept.length !== prevIds.length || kept.some((k, i) => k !== prevIds[i])
}

/** 순수 계산(시험용): 이전 표시 상태를 바탕으로 이번에 보일 순서를 정한다. */
export function nextOrder(
  tickets: Ticket[],
  prev: { ids: string[]; eff: Map<string, Eff>; last?: Map<string, Stable> },
  now: number,
  frozen: boolean,
): { list: Stable[]; eff: Map<string, Eff>; wake: number | null } {
  const { eff, wake } = settle(tickets, prev.eff, now)
  // 받은 순서(App 정렬)를 지키되 묶음은 자리 잡은 상태로
  const sorted = tickets.map((t, i) => ({ t, i, s: eff.get(t.id)!.status })).sort((a, b) => rank(a.t, a.s) - rank(b.t, b.s) || a.i - b.i).map((x) => ({ t: x.t, status: x.s }))
  let list = freezeOrder(sorted, (x) => x.t.id, { ids: prev.ids, last: prev.last ?? new Map() }, frozen)
  // 얼린 동안은 옛 자리에 옛 묶음(표시 상태)으로 둔다. 새 상태를 쓰면 옛 자리에서 묶음이 갈라져
  // 같은 이름의 묶음이 둘 생기고 같은 세션이 두 번 보였다(W41 ①). 풀리면 새 묶음으로 옮긴다
  if (frozen && prev.last) list = list.map((x) => { const p = prev.last!.get(x.t.id); return p ? { t: x.t, status: p.status } : x })
  return { list, eff, wake }
}

/** 손이 목록에 닿아 있나: 포인터가 위에(마우스), 누르는 중(손가락), 스크롤 중과 그 뒤 1초. 풀리면 다시 그린다. */
function useHandsOn(box: RefObject<HTMLElement | null>, redraw: () => void): () => boolean {
  const s = useRef({ holdUntil: 0, over: false, down: false })
  useEffect(() => {
    const el = box.current
    if (!el) return
    const st = s.current
    const hold = () => { st.holdUntil = Date.now() + THAW; window.setTimeout(redraw, THAW + 20) }
    const enter = () => { st.over = true }
    const leave = () => { st.over = false; hold() }
    const down = () => { st.down = true }
    const up = () => { if (st.down) { st.down = false; hold() } }
    el.addEventListener('pointerenter', enter)
    el.addEventListener('pointerleave', leave)
    el.addEventListener('pointerdown', down)
    window.addEventListener('pointerup', up)
    window.addEventListener('pointercancel', up)
    el.addEventListener('scroll', hold, { passive: true })
    return () => {
      el.removeEventListener('pointerenter', enter)
      el.removeEventListener('pointerleave', leave)
      el.removeEventListener('pointerdown', down)
      window.removeEventListener('pointerup', up)
      window.removeEventListener('pointercancel', up)
      el.removeEventListener('scroll', hold)
    }
  }, [box, redraw])
  // 마우스(hover)는 위에 있는 동안 얼린다. 손가락은 닿아 있는 동안(down)과 뗀 뒤 1초
  return () => { const st = s.current; return st.down || (st.over && matchMedia('(hover: hover)').matches) || Date.now() < st.holdUntil }
}

function useRedraw() {
  const [, tick] = useState(0)
  const r = useRef(() => tick((n) => n + 1))
  return r.current
}

/** 3초 뒤 옮길 것이 있으면 그때 다시 그린다 */
function useWake(wake: number | null, redraw: () => void) {
  useEffect(() => {
    if (wake == null) return
    const id = window.setTimeout(redraw, Math.max(0, wake - Date.now()) + 20)
    return () => clearTimeout(id)
  })
}

/** 작업 목록·확인 필요 줄: 상태 묶음 + 얼림. */
export function useStableOrder(tickets: Ticket[], box: RefObject<HTMLElement | null>, freeze = false) {
  const redraw = useRedraw()
  const handsOn = useHandsOn(box, redraw)
  const s = useRef({ ids: [] as string[], eff: new Map<string, Eff>(), last: new Map<string, Stable>(), movedAt: 0 }).current
  const now = Date.now()
  const r = nextOrder(tickets, s, now, freeze || handsOn()) // 고르기 모드 동안도 얼린다(고른 줄이 손 밑에서 움직이지 않게)
  const ids = r.list.map((x) => x.t.id)
  if (moved(s.ids, ids)) s.movedAt = now
  s.ids = ids
  s.eff = r.eff
  s.last = new Map(r.list.map((x) => [x.t.id, x]))
  useWake(r.wake, redraw)
  return { list: r.list, recentlyMoved: () => Date.now() - s.movedAt < MOVED }
}

/** 대시보드 나무: 같은 부모 아래 순서에 쓸 자리 잡은 상태(3초 규칙). 키 문자열이 같으면 같은 Map을 돌려준다. */
export function useSettledStatus(tickets: Ticket[]): Map<string, Status> {
  const redraw = useRedraw()
  const s = useRef({ eff: new Map<string, Eff>(), key: '', out: new Map<string, Status>() }).current
  const r = settle(tickets, s.eff, Date.now())
  s.eff = r.eff
  const key = [...r.eff].map(([k, e]) => `${k}:${e.status}`).join('|')
  if (key !== s.key) { s.key = key; s.out = new Map([...r.eff].map(([k, e]) => [k, e.status])) }
  useWake(r.wake, redraw)
  return s.out
}

/** 아무 목록이나 얼림만(휴대폰 대시보드 들여쓴 목록, W21b). */
export function useFrozenList<T>(items: T[], id: (x: T) => string, box: RefObject<HTMLElement | null>) {
  const redraw = useRedraw()
  const handsOn = useHandsOn(box, redraw)
  const s = useRef({ ids: [] as string[], last: new Map<string, T>(), movedAt: 0 }).current
  const list = freezeOrder(items, id, s, handsOn())
  const ids = list.map(id)
  if (moved(s.ids, ids)) s.movedAt = Date.now()
  s.ids = ids
  s.last = new Map(list.map((x) => [id(x), x]))
  return { list, recentlyMoved: () => Date.now() - s.movedAt < MOVED }
}
