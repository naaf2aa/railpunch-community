// node --test scripts/marks.test.ts : 프로젝트 종이 색·티켓 강조(1.2.0)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { paint, isMark, isTint } from '../src/marks.ts'

test('열쇠는 서버 목록과 같은 것만, 모르는 값은 없음', () => {
  assert.equal(isTint('yellow'), true)
  assert.equal(isTint('red'), false)
  assert.equal(isMark('ink'), true)
  assert.equal(isMark('green'), false)
  assert.deepEqual(paint('red', 'purple', false, 'tk'), { cls: '', vars: {} })
})

test('끝남은 종이 색을 빼고 강조만 남긴다', () => {
  assert.equal(paint('mint', 'teal', true, 'tk').cls, ' tk--mark')
  const p = paint('mint', 'teal', false, 'dcell')
  assert.equal(p.cls, ' dcell--tint dcell--mark')
  assert.equal(p.vars['--tint'], 'var(--tint-mint)')
  assert.equal(p.vars['--mark-ink'], 'var(--mark-teal-ink)')
})
