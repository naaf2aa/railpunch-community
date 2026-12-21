// node --test scripts/setupHelp.test.ts : 첫 실행 설치 도우미 판정(1.2.0)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { SEEN_GRACE_MS, autoShow, installFail, needOf, nextKey, queueOf, rowState, type Tools } from '../src/setupHelp.ts'

const T = (c: boolean, x: boolean, g: boolean, extra: Partial<Tools> = {}): Tools => ({ claude: { found: c }, codex: { found: x }, git: { found: g }, ...extra })

test('모양: tools 없음·셋 다 있음은 띄우지 않음, 둘 다 없음·하나만 없음·git만 없음', () => {
  assert.equal(needOf(null), null)
  assert.equal(needOf({ claude: { found: false } }), null) // 칸이 덜 왔으면(첫 찾기 전) 띄우지 않는다
  assert.equal(needOf(T(true, true, true)), null)
  assert.deepEqual(needOf(T(false, false, true)), { kind: 'none', missing: ['claude', 'codex'], have: [], git: false })
  assert.deepEqual(needOf(T(true, false, false)), { kind: 'one', missing: ['codex'], have: ['claude'], git: true })
  assert.deepEqual(needOf(T(true, true, false)), { kind: 'git', missing: [], have: ['claude', 'codex'], git: true })
})

test('차례: git 먼저, 고른 에이전트만', () => {
  assert.deepEqual(queueOf(needOf(T(false, false, false))!, 'both'), ['git', 'claude', 'codex'])
  assert.deepEqual(queueOf(needOf(T(false, false, true))!, 'codex'), ['codex'])
  assert.deepEqual(queueOf(needOf(T(true, false, true))!, 'both'), ['codex'])
  assert.deepEqual(queueOf(needOf(T(true, true, false))!, 'both'), ['git'])
})

test('줄 상태: 찾으면 준비됨, 셸 열림이면 설치하는 중, 닫혔는데 못 찾으면 마치지 못함(본 적 없으면 잠깐 기다림)', () => {
  const now = 100_000
  assert.equal(rowState('codex', T(true, false, true), undefined, now), 'wait')
  assert.equal(rowState('codex', T(true, true, true), { at: now, seen: false }, now), 'ready')
  assert.equal(rowState('codex', T(true, false, true, { codex: { found: false, installing: 'R-1' } }), { at: now, seen: false }, now), 'busy')
  assert.equal(rowState('codex', T(true, false, true), { at: now - 1000, seen: false }, now), 'busy')
  assert.equal(rowState('codex', T(true, false, true), { at: now - SEEN_GRACE_MS - 1, seen: false }, now), 'fail')
  assert.equal(rowState('codex', T(true, false, true), { at: now, seen: true }, now), 'fail')
  assert.equal(rowState('codex', T(true, false, true, { codex: { found: false, installing: 'R-1' } }), undefined, now), 'busy') // 다른 화면에서 연 설치
})

test('다음 보낼 것: 앞 줄이 끝나야(준비됨·마치지 못함), 보낸 줄은 다시 안 보냄', () => {
  assert.equal(nextKey(['git', 'claude'], { git: 'wait', claude: 'wait' }, {}), 'git')
  assert.equal(nextKey(['git', 'claude'], { git: 'busy', claude: 'wait' }, { git: { at: 1, seen: true } }), null)
  assert.equal(nextKey(['git', 'claude'], { git: 'ready', claude: 'wait' }, {}), 'claude')
  assert.equal(nextKey(['git', 'claude'], { git: 'fail', claude: 'wait' }, { git: { at: 1, seen: true } }), 'claude')
  assert.equal(nextKey(['git', 'claude'], { git: 'ready', claude: 'ready' }, {}), null)
})

test('저절로 띄우기: 휴대폰·나중에·가려짐은 아니고, 다시 묻지 않기는 둘 다 없을 때 무시', () => {
  const none = needOf(T(false, false, true)), one = needOf(T(true, false, true))
  assert.equal(autoShow({ phone: false, need: one, never: false, later: false, busy: false }), true)
  assert.equal(autoShow({ phone: true, need: one, never: false, later: false, busy: false }), false)
  assert.equal(autoShow({ phone: false, need: one, never: true, later: false, busy: false }), false)
  assert.equal(autoShow({ phone: false, need: none, never: true, later: false, busy: false }), true)
  assert.equal(autoShow({ phone: false, need: one, never: false, later: true, busy: false }), false)
  assert.equal(autoShow({ phone: false, need: one, never: false, later: false, busy: true }), false)
  assert.equal(autoShow({ phone: false, need: null, never: false, later: false, busy: false }), false)
})

test('POST 실패 문구', () => {
  assert.equal(installFail({ code: 'mac-only' }), 'setupHelp.errMacOnly')
  assert.equal(installFail({ code: 'start-failed' }), 'setupHelp.errStart')
  assert.equal(installFail(undefined), 'setupHelp.errStart')
})
