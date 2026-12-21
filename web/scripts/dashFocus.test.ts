// node --test scripts/dashFocus.test.ts : 대시보드 「집중」 칸 나누기(12/12 UI 개편 ①)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { focusCol, midnightOf, readDashMode, splitFocus, stateSince } from '../src/dashFocus.ts'

const now = new Date(2026, 11, 12, 15, 0).getTime() // 12/12 15:00(기기 시간)
const mid = midnightOf(now)
const H = 3_600_000
type S = 'needs' | 'running' | 'dispatching' | 'queued' | 'idle' | 'done'
let n = 0
const tk = (status: S, o: { p?: string | null; at?: number; created?: number; shell?: boolean } = {}) => ({
  id: `R-${++n}`, status, projectId: o.p === undefined ? 'a' : o.p, createdAt: o.created ?? now - 10 * H,
  stateAt: status === 'done' ? undefined : o.at, doneAt: status === 'done' ? o.at : undefined, shellUnknown: o.shell,
})

test('자정은 기기 시간 0시', () => {
  assert.equal(new Date(mid).getHours(), 0)
  assert.equal(new Date(mid).getDate(), 12)
})

test('칸: 확인 필요 → 띠, 일하는 중·나누는 중 → 일하는 중, 대기 → 대기, 오늘 쉬는 중·오늘 끝남만', () => {
  assert.equal(focusCol(tk('needs'), mid), 'needs')
  assert.equal(focusCol(tk('running'), mid), 'work')
  assert.equal(focusCol(tk('dispatching'), mid), 'work')
  assert.equal(focusCol(tk('queued'), mid), 'wait')
  assert.equal(focusCol(tk('idle', { at: mid + H }), mid), 'idle')
  assert.equal(focusCol(tk('idle', { at: mid - H }), mid), null) // 어제부터 쉬는 중
  assert.equal(focusCol(tk('done', { at: mid + 1 }), mid), 'done')
  assert.equal(focusCol(tk('done', { at: mid - 1 }), mid), null)
  assert.equal(focusCol(tk('running', { shell: true }), mid), null) // 상태 모르는 셸은 집중 밖
})

test('상태 시각을 모르면 만든 시각으로 판정', () => {
  const t = tk('idle', { created: mid + 2 * H })
  assert.equal(stateSince(t), mid + 2 * H)
  assert.equal(focusCol(t, mid), 'idle')
})

test('차례: 확인 필요·일하는 중은 오래된 것 먼저, 쉬는 중·끝남은 최근 것 먼저', () => {
  const a = tk('needs', { at: now - 2 * H }), b = tk('needs', { at: now - 5 * H })
  const d1 = tk('done', { at: now - 3 * H }), d2 = tk('done', { at: now - H })
  const i1 = tk('idle', { at: now - 4 * H }), i2 = tk('idle', { at: now - H })
  const f = splitFocus([a, b, d1, d2, i1, i2], [{ id: 'a' }], now)
  assert.deepEqual(f.needs.map((t) => t.id), [b.id, a.id])
  assert.deepEqual(f.done.map((t) => t.id), [d2.id, d1.id])
  assert.deepEqual(f.idle.map((t) => t.id), [i2.id, i1.id])
})

test('조용한 프로젝트: 집중에 보일 세션이 없는 프로젝트, 마지막 움직임 시각과 함께. 세션 없는 기본 프로젝트는 뺀다', () => {
  const old = tk('done', { p: 'b', at: mid - 3 * 24 * H })
  const live = tk('running', { p: 'a' })
  const shell = tk('running', { p: 'c', shell: true, at: now - H })
  const f = splitFocus([old, live, shell], [{ id: 'a' }, { id: 'b' }, { id: 'c' }, { id: 'd' }, { id: 'def', dflt: true }], now)
  assert.deepEqual(f.quiet, [{ id: 'b', last: mid - 3 * 24 * H }, { id: 'c', last: now - H }, { id: 'd' }])
  assert.deepEqual(f.work.map((t) => t.id), [live.id])
})

test('보이지 않는 프로젝트(사이드바 거르기 밖)의 세션은 넣지 않는다', () => {
  const f = splitFocus([tk('needs', { p: 'x' }), tk('needs', { p: null })], [{ id: 'a' }], now)
  assert.equal(f.needs.length, 0)
  assert.deepEqual(f.quiet, [{ id: 'a' }])
  // 프로젝트 거르기가 없으면 프로젝트 없는 세션(목적지 고르는 중·원격)도 넣는다
  const g = splitFocus([tk('dispatching', { p: null })], [{ id: 'a' }], now, true)
  assert.equal(g.work.length, 1)
})

test('보기: 기본은 집중, 저장 값이 all일 때만 전체', () => {
  assert.equal(readDashMode(null), 'focus')
  assert.equal(readDashMode('all'), 'all')
  assert.equal(readDashMode('tree'), 'focus')
})
