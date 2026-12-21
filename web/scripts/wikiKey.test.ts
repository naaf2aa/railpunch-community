// node --test scripts/wikiKey.test.ts : 위키 열쇠 키체인 한 줄(⑨)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { keyFromFail, wikiKeyLine } from '../src/wikiKey.ts'

test('state별 문구 키, 모르는 state는 서버 msg, 없으면 띠 없음', () => {
  assert.deepEqual(wikiKeyLine({ state: 'denied', msg: 'x' }), { key: 'wikiKey.denied' })
  assert.deepEqual(wikiKeyLine({ state: 'waiting' }), { key: 'wikiKey.waiting' })
  assert.deepEqual(wikiKeyLine({ state: 'error', msg: '서버 글' }), { key: 'wikiKey.error' })
  assert.deepEqual(wikiKeyLine({ state: 'locked', msg: '새 글' }), { msg: '새 글' })
  assert.equal(wikiKeyLine({ state: 'constructor' }), null)
  assert.equal(wikiKeyLine({ state: '' }), null)
  assert.equal(wikiKeyLine(undefined), null)
})

test('봉인 노트 GET 403 no-key는 reason으로 같은 띠, code가 없으면(옛 서버) null', () => {
  assert.deepEqual(keyFromFail({ code: 'no-key', reason: 'denied', error: 'e' }), { state: 'denied', msg: 'e' })
  assert.deepEqual(keyFromFail({ code: 'no-key', reason: 'missing' }), { state: 'missing', msg: undefined })
  assert.deepEqual(keyFromFail({ code: 'no-key', reason: '?' }), { state: 'error', msg: undefined })
  assert.equal(keyFromFail({ error: '키체인 접근이 거부되었습니다' }), null)
  assert.equal(keyFromFail(undefined), null)
  assert.deepEqual(wikiKeyLine({ state: 'missing' }), { key: 'wikiKey.missing' })
})
