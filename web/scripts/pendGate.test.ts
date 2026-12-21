// node --test scripts/pendGate.test.ts : 대기 메시지 안내가 지난 reason을 지금 권한 창으로 말하지 않는지(검토, 12/18)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { liveGate, pendGate, pendGateHintKey, sendErrView } from '../src/pendGate.ts'

const idle = { status: 'idle' }
const working = { status: 'running' }
const perm = { status: 'needs', need: { kind: 'permission' } }

test('지난 reason=waiting은 쉬는·일하는 세션에서 권한 창 안내가 아니다(사용자 보고)', () => {
  for (const t of [idle, working]) {
    assert.equal(pendGate(t, { auto: true, reason: 'waiting' }), 'held')
    assert.notEqual(pendGateHintKey(pendGate(t, { auto: true, reason: 'waiting' })), 'detail.hintWaiting')
    assert.equal(pendGate(t, { auto: true, reason: 'typing' }), 'held') // 지난 치던 글도 지금 치는 중이라 하지 않음
    assert.equal(pendGate(t, { reason: 'waiting' }), null) // 자동 전달이 아닌 건에는 미뤄짐 안내 없음
    assert.equal(pendGate(t, {}), null)
  }
})

test('지금 막는 것은 지난 reason보다 먼저, 종류대로', () => {
  assert.equal(pendGate(perm, {}), 'permission')
  assert.equal(pendGate({ status: 'needs', need: { kind: 'decide' } }, { auto: true, reason: 'typing' }), 'permission')
  assert.equal(pendGate({ status: 'needs', need: { kind: 'question' } }, { auto: true, reason: 'waiting' }), 'question')
  assert.equal(pendGate({ status: 'needs', need: { kind: 'trust' } }, {}), 'screen')
  assert.equal(pendGate({ status: 'idle', hooksTrust: true }, {}), 'screen')
  assert.equal(pendGate({ status: 'running', typing: true }, { auto: true, reason: 'waiting' }), 'typing')
  assert.equal(pendGateHintKey('permission'), 'detail.hintWaiting')
  assert.equal(pendGateHintKey('question'), 'detail.hintQuestion')
})

test('열린 질문(railpunch_ask, need 없음)·Railpunch 카드는 터미널 입력을 막지 않는다', () => {
  assert.equal(liveGate({ status: 'needs' }), null)
  assert.equal(liveGate({ status: 'needs', need: { kind: 'dispatch' } }), null)
  assert.equal(liveGate({ status: 'needs', need: { kind: 'dispatchConfirm' } }), null)
  assert.equal(liveGate({ status: 'done', need: { kind: 'permission' } }), null)
})

test('409 waiting 거절은 지금 상태로 다시 말하고, 상태를 모르면 중립 문구', () => {
  const e = { message: '서버 문구', status: 409, reason: 'waiting' }
  assert.deepEqual(sendErrView(e, idle), { key: 'detail.errHeld', text: '서버 문구', typing: false })
  assert.equal(sendErrView(e, working).key, 'detail.errHeld')
  assert.equal(sendErrView(e).key, 'detail.errHeld')
  assert.equal(sendErrView(e, perm).key, 'detail.errPermission')
  assert.equal(sendErrView(e, { status: 'needs', need: { kind: 'question' } }).key, 'detail.errQuestion')
  assert.equal(sendErrView(e, { status: 'idle', hooksTrust: true }).key, 'detail.errScreen')
  assert.equal(sendErrView(e, perm).typing, false) // waiting에는 「입력창으로」 단추를 붙이지 않는다
})

test('409 typing·reason 없는 409는 그대로 치던 글(입력창으로 단추 유지)', () => {
  assert.deepEqual(sendErrView({ message: 'm', status: 409, reason: 'typing' }, idle), { key: null, text: 'm', typing: true })
  assert.equal(sendErrView({ message: 'm', status: 409 }).typing, true)
  assert.deepEqual(sendErrView({ message: 'x', status: 500 }), { key: null, text: 'x', typing: false })
})

test('7개 언어 사전에 새 키가 있고 whyWaiting이 권한 창이라 단정하지 않는다', () => {
  const keys = ['hintQuestion', 'hintScreen', 'hintHeld', 'errPermission', 'errQuestion', 'errScreen', 'errHeld']
  for (const l of ['ko', 'en', 'ja', 'zh-Hans', 'zh-Hant', 'es', 'fr']) {
    const d = JSON.parse(readFileSync(new URL(`../src/i18n/${l}.json`, import.meta.url), 'utf8'))
    for (const k of keys) assert.ok(typeof d.detail[k] === 'string' && d.detail[k], `${l} detail.${k}`)
  }
  const ko = JSON.parse(readFileSync(new URL('../src/i18n/ko.json', import.meta.url), 'utf8'))
  assert.doesNotMatch(ko.inbox.whyWaiting, /권한 창/)
  assert.equal(ko.detail.errHeld, '이 세션은 지금 입력을 받을 수 없는 상태입니다. 잠시 뒤 다시 보내 주세요') // 서버 errWaiting 새 원문과 같게
})

test('Detail·MobileInbox가 지난 reason으로 권한 창 안내를 직접 만들지 않는다(회귀)', () => {
  for (const f of ['Detail.tsx', 'MobileInbox.tsx']) {
    const s = readFileSync(new URL(`../src/${f}`, import.meta.url), 'utf8')
    assert.doesNotMatch(s, /reason === 'waiting'\)?\s*\?\s*tr\('detail\.hintWaiting'\)/, f)
    assert.doesNotMatch(s, /e\.status === 409 \|\| e\.reason === 'typing'/, f)
  }
})
