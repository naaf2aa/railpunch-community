// node --test scripts/backStack.test.ts : 시스템 뒤로 가기 판정(1.2.x)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { onBack } from '../src/backStack.ts'

test('뒤로 가기는 맨 위 층 하나를 닫는다', () => {
  assert.deepEqual(onBack(1, [1, 2]), { close: [2], skip: false })
  assert.deepEqual(onBack(0, [1]), { close: [1], skip: false })
})

test('목록 맨 위(쌓인 층 없음)는 아무것도 닫지 않는다 — 앱을 나감', () => {
  assert.deepEqual(onBack(0, []), { close: [], skip: false })
})

test('단추로 닫아 죽은 칸에 닿으면 위 층을 닫고 한 칸 더 넘긴다', () => {
  assert.deepEqual(onBack(2, [1, 3]), { close: [3], skip: true })
  assert.deepEqual(onBack(2, []), { close: [], skip: true })
})
