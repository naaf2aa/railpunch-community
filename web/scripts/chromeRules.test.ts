// node --test scripts/chromeRules.test.ts : 「Chrome 켜기」(1.2.0)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { chromeMenu, chromeSend, chromeSwitch, chromeTag, reopenBody } from '../src/chromeRules.ts'

test('스위치: Mac 화면·이 Mac·Claude Code·프로젝트를 골랐을 때만', () => {
  const ok = { phone: false, agent: 'claude', remote: false, projectId: 'rail' }
  assert.equal(chromeSwitch(ok), true)
  assert.equal(chromeSwitch({ ...ok, phone: true }), false)
  assert.equal(chromeSwitch({ ...ok, remote: true }), false)
  for (const agent of ['codex', 'auto', 'zsh']) assert.equal(chromeSwitch({ ...ok, agent }), false, agent)
  assert.equal(chromeSwitch({ ...ok, projectId: 'auto' }), false) // 「알아서」는 서버가 버림
})

test('실어 보냄: 켰고 Claude이고 디스패처·다시 쓰기가 아닐 때만', () => {
  assert.equal(chromeSend({ chrome: true, agent: 'claude', dispatched: false, reused: false }), true)
  assert.equal(chromeSend({ chrome: false, agent: 'claude', dispatched: false, reused: false }), false)
  assert.equal(chromeSend({ chrome: true, agent: 'codex', dispatched: false, reused: false }), false)
  assert.equal(chromeSend({ chrome: true, agent: 'claude', dispatched: true, reused: false }), false)
  assert.equal(chromeSend({ chrome: true, agent: 'claude', dispatched: false, reused: true }), false)
})

test('메뉴: Chrome 꺼진 이 Mac Claude 세션에만, 일하는 중·확인 필요·대기면 꺼짐', () => {
  const t = { agent: 'claude', status: 'idle', liveId: 's1' }
  assert.deepEqual(chromeMenu(t, false), { hidden: false, disabled: false, why: null })
  assert.deepEqual(chromeMenu({ ...t, status: 'done' }, false), { hidden: false, disabled: false, why: null })
  for (const status of ['running', 'needs', 'queued']) assert.deepEqual(chromeMenu({ ...t, status }, false), { hidden: false, disabled: true, why: 'busy' }, status)
  assert.deepEqual(chromeMenu({ ...t, pending: [{}] }, false), { hidden: false, disabled: true, why: 'held' }) // 줄 선 글(서버 409 busy와 같음)
  assert.equal(chromeMenu(t, true).hidden, true)
  assert.equal(chromeMenu({ ...t, chrome: true }, false).hidden, true)
  assert.equal(chromeMenu({ ...t, agent: 'codex' }, false).hidden, true)
  assert.equal(chromeMenu({ ...t, mac: { id: 'm2' } }, false).hidden, true)
})

test('머리 표시: chrome 세션, Mac 화면·이 Mac만', () => {
  assert.equal(chromeTag({ chrome: true }, false), true)
  assert.equal(chromeTag({ chrome: true }, true), false)
  assert.equal(chromeTag({ chrome: true, mac: {} }, false), false)
  assert.equal(chromeTag({}, false), false)
})

test('보관함 다시 열기: 옛 세션이 Chrome이면 그대로, 휴대폰은 보내지 않음', () => {
  assert.deepEqual(reopenBody({ chrome: true, agent: 'claude' }, false), { chrome: true })
  assert.deepEqual(reopenBody({ chrome: true, agent: 'claude' }, true), {})
  assert.deepEqual(reopenBody({ chrome: true, agent: 'codex' }, false), {}) // Codex는 chrome 칸을 보내지 않음
  assert.deepEqual(reopenBody({}, false), {})
})
