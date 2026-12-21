// node --test scripts/idleHide.test.ts : 쉬는 중 숨기기(1.3.0 다음 판, DESIGN 「### 쉬는 중 숨기기」)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { allShownCount, idleHidden } from '../src/idleHide.ts'

const on = { on: true, keep: new Set<string>() }
const idle = { id: 'R-1', status: 'idle' as const }

test('켜졌을 때 쉬는 중만 숨기고, 꺼졌거나 「쉬는 중」 칩(null)이면 숨기지 않는다', () => {
  assert.equal(idleHidden(idle, on), true)
  assert.equal(idleHidden(idle, { on: false, keep: new Set() }), false)
  assert.equal(idleHidden(idle, null), false)
  for (const status of ['needs', 'running', 'dispatching', 'queued', 'done'] as const) assert.equal(idleHidden({ id: 'R-1', status }, on), false, status)
})

test('상태를 알 수 없는 셸·원격, 훅 다시 믿기 줄은 숨기지 않는다', () => {
  assert.equal(idleHidden({ ...idle, shellUnknown: true }, on), false)
  assert.equal(idleHidden({ ...idle, hooksTrust: true }, on), false)
})

test('지금 연 세션(keep)은 남는다', () => {
  assert.equal(idleHidden(idle, { on: true, keep: new Set(['R-1']) }), false)
  assert.equal(idleHidden(idle, { on: true, keep: new Set(['R-2']) }), true)
})

test('목록은 자리 잡은 상태도 쉬는 중일 때만 숨긴다: 쉬는 중이 될 땐 천천히, 깨어나면 바로 보인다', () => {
  assert.equal(idleHidden(idle, on, 'running'), false) // 막 쉬는 중이 됨(3초 안): 아직 보임
  assert.equal(idleHidden({ id: 'R-1', status: 'needs' }, on, 'idle'), false) // 막 깨어남: 바로 보임
  assert.equal(idleHidden(idle, on, 'idle'), true)
})

test('「전체」 칩 숫자는 고른 칩과 상관없이 단추 상태로 센다(「쉬는 중」 칩을 골라도 같음)', () => {
  const ts = [{ id: 'a', status: 'idle' as const }, { id: 'b', status: 'running' as const }, { id: 'c', status: 'idle' as const, hooksTrust: true }, { id: 'd', status: 'idle' as const }]
  assert.equal(allShownCount(ts, true, new Set()), 2)
  assert.equal(allShownCount(ts, true, new Set(['d'])), 3)
  assert.equal(allShownCount(ts, false, new Set()), 4)
})
