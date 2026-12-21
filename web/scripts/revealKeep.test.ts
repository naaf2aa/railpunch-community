// node --test scripts/revealKeep.test.ts : 목록이 고른 세션을 따라가는 규칙(1.3.0 실기 a1)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { inView, keepReveal } from '../src/revealKeep.ts'

test('순서만 바뀌면 고른 줄이 보이던 때만 따라간다(위로 올려 둔 목록을 끌어내리지 않음)', () => {
  assert.equal(keepReveal(false, false), false) // a1: 사람이 스크롤로 벗어나 있음 → 그대로
  assert.equal(keepReveal(false, true), true) // 보던 줄이 자리를 옮김 → 따라감
  assert.equal(keepReveal(true, false), true) // 새로 고름 → 보여 줌
})

test('보이는 범위 판정', () => {
  const view = { top: 60, bottom: 800 }
  assert.equal(inView({ top: 900, bottom: 960 }, view), false) // 아래 밖
  assert.equal(inView({ top: 0, bottom: 60 }, view), false) // 위 밖(경계만 닿음)
  assert.equal(inView({ top: 780, bottom: 840 }, view), true) // 걸쳐 보임
  assert.equal(inView({ top: 100, bottom: 160 }, view), true)
})
