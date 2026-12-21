// node --test scripts/askCard.test.ts : 세션 질문 카드(railpunch_ask, 1.2.0)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { askChanged, askFail, holdAnswer, parseAskOption, quickAsk, askOptionId } from '../src/askRules.ts'

test('빠른 답 줄: 고르기 2개 이하·각 20자 안이면 단추, 아니면 「답하기」', () => {
  assert.deepEqual(quickAsk({ id: 'a', question: 'q', options: ['예', '아니오'] }), { kind: 'buttons', options: ['예', '아니오'] })
  assert.deepEqual(quickAsk({ id: 'a', question: 'q', options: ['1', '2', '3'] }), { kind: 'open' })
  assert.deepEqual(quickAsk({ id: 'a', question: 'q', options: ['예', '가'.repeat(21)] }), { kind: 'open' })
  assert.deepEqual(quickAsk({ id: 'a', question: 'q' }), { kind: 'open' })
})

test('선택지 id는 ask:<n>·ask:open, 다른 것은 null', () => {
  assert.equal(parseAskOption(askOptionId(1)), 1)
  assert.equal(parseAskOption(askOptionId('open')), 'open')
  assert.equal(parseAskOption('allow'), null)
  assert.equal(parseAskOption('ask:x'), null)
})

test('답하기 실패: 409 stale은 지금 질문, 404 no-ask·ended', () => {
  const now = { id: 'ask-2', question: '새 질문' }
  assert.deepEqual(askFail({ status: 409, data: { code: 'stale', ask: now } }), { kind: 'stale', ask: now })
  assert.deepEqual(askFail({ status: 409, data: { code: 'stale', ask: null } }), { kind: 'stale', ask: null })
  assert.deepEqual(askFail({ status: 404, data: { code: 'no-ask' } }), { kind: 'noAsk' })
  assert.deepEqual(askFail({ status: 404, data: { code: 'ended' } }), { kind: 'ended' })
  assert.deepEqual(askFail({ status: 500, message: 'x' }), { kind: 'other', msg: 'x' })
})

test('줄에 선 답 글(ask.go askAnswerText 형식 그대로): 고름만 · 고름+덧붙임 · 닫음, 덧붙임 앞 40자, 그 밖은 null', () => {
  // 고름만: 번호는 떼고 고른 글
  assert.deepEqual(holdAnswer('[사람 → 답] ask-1a2b 「배포할까요?」\n고름: 2. 아니오'), { kind: 'answer', text: '아니오' })
  // 고름+덧붙임: 고른 글이 먼저
  assert.deepEqual(holdAnswer('[사람 → 답] ask-1a2b 「배포할까요?」\n고름: 1. 예\n덧붙임: 503 문구 확인 뒤에'), { kind: 'answer', text: '예' })
  // 닫음
  assert.deepEqual(holdAnswer('[사람 → 답] ask-1a2b 「배포할까요?」\n답 없이 닫았습니다. 이 질문의 답을 기다리지 말고 할 수 있는 만큼 진행하세요.'), { kind: 'dismiss' })
  // 글 답만
  assert.deepEqual(holdAnswer('[사람 → 답] ask-1 「q」\n덧붙임: ' + '가'.repeat(45)), { kind: 'answer', text: '가'.repeat(40) + '…' })
  // 고른 글 자체가 「3. …」로 시작해도 서버 번호만 뗀다
  assert.deepEqual(holdAnswer('[사람 → 답] ask-1 「q」\n고름: 1. 3. 단계로'), { kind: 'answer', text: '3. 단계로' })
  assert.equal(holdAnswer('그냥 보낸 글'), null)
})

test('질문이 바뀌었나', () => {
  assert.equal(askChanged('a', { id: 'b', question: 'q' }), true)
  assert.equal(askChanged('a', { id: 'a', question: 'q' }), false)
  assert.equal(askChanged(null, { id: 'a', question: 'q' }), false)
})

import { ASK_LOCK_MS, askLocked } from '../src/askRules.ts'
test('질문이 바뀐 직후 600ms 안에 보내면 가지 않는다(키보드 포함), 지나면 간다', () => {
  const changed = 1_000_000, until = changed + ASK_LOCK_MS
  assert.equal(askLocked(changed + 10, until), true)
  assert.equal(askLocked(changed + 599, until), true)
  assert.equal(askLocked(changed + 600, until), false)
  assert.equal(askLocked(changed, 0), false)
})
