// node --test scripts/shiftGuard.test.ts : 배치가 밀린 직후 600ms 누름 무시(1.2.0, 12/10 R-09 의도치 않은 끝내기)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { HOLD_MS, justShifted, noteShift, resetShift, SHIFT_MS } from '../src/shiftGuard.ts'

test('밀린 적 없으면 누름을 받는다', () => {
  resetShift()
  assert.equal(justShifted(1_000_000), false)
})

test('묶음이 사라진 뒤 600ms 안의 누름은 무시, 지나면 받는다', () => {
  resetShift()
  noteShift(10_000)
  assert.equal(SHIFT_MS, 600)
  assert.equal(justShifted(10_000), true)
  assert.equal(justShifted(10_599), true)
  assert.equal(justShifted(10_600), false)
  // R-09 사고: 사라지고 1초 뒤 눌림 → 자리를 HOLD_MS(900ms) 두었다가 접을 때 다시 적으므로 그때부터 600ms도 막힌다
  noteShift(10_000 + HOLD_MS)
  assert.equal(justShifted(11_000), true)
  assert.equal(justShifted(10_000 + HOLD_MS + SHIFT_MS), false)
})
