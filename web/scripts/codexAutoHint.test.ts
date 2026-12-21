// node --test scripts/codexAutoHint.test.ts : Codex 「파일 수정은 자동 허용」 안내(1.2.0)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { codexAutoHint } from '../src/codexAutoHint.ts'

const on = { agent: 'codex', permission: 'auto-edit', remote: false, pickMode: false }
test('Codex + 자동 허용일 때만 보인다', () => {
  assert.equal(codexAutoHint(on), true)
  assert.equal(codexAutoHint({ ...on, permission: 'ask' }), false)
  for (const agent of ['claude', 'auto', 'zsh', 'bash']) assert.equal(codexAutoHint({ ...on, agent }), false, agent)
  assert.equal(codexAutoHint({ ...on, remote: true }), false) // 원격지(다른 Mac)
  assert.equal(codexAutoHint({ ...on, pickMode: true }), false) // 있는 세션에 보내기
})
