// node --test scripts/shelfReopen.test.ts : 보관함 「다시 열기」 Claude·Codex(1.2.0)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { canReopen, reopenTip } from '../src/shelfReopen.ts'

test('대화 번호가 있는 Claude·Codex만 다시 연다', () => {
  assert.equal(canReopen({ agent: 'claude', claudeSession: 'c1' }), true)
  assert.equal(canReopen({ agent: 'codex', codexSession: 'u1' }), true)
  assert.equal(canReopen({ agent: 'codex' }), false) // 12/10 이전 보관 Codex
  assert.equal(canReopen({ agent: 'claude' }), false)
  assert.equal(canReopen({ agent: 'codex', claudeSession: 'c1' }), false) // 짝이 맞아야
  assert.equal(canReopen({ agent: 'claude', codexSession: 'u1' }), false)
  assert.equal(canReopen({ agent: 'zsh', claudeSession: 'c1' }), false)
})

test('이지 비서 항목(kind assistant)은 다시 열지 않는다', () => {
  assert.equal(canReopen({ agent: 'claude', claudeSession: 'c1', kind: 'assistant' }), false)
  assert.equal(canReopen({ agent: 'codex', codexSession: 'u1', kind: 'assistant' }), false)
  assert.equal(canReopen({ agent: 'claude', claudeSession: 'c1', kind: '' }), true) // 보통 항목은 칸이 없거나 비어 있음
})

test('툴팁 열쇠: Codex는 codex resume', () => {
  assert.equal(reopenTip({ agent: 'codex' }), 'shelf.pickUpCodex')
  assert.equal(reopenTip({ agent: 'claude' }), 'shelf.pickUpThisConversation')
})
