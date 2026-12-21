// node --test scripts/permission.test.ts : 새 요청 권한 칸(1.4.1 「묻기」는 늘 묻기, 서버 main.go validPermission)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { PERMISSION_CHOICES, permissionKey, toPermission } from '../src/permission.ts'

test('칸은 셋, 서버가 받는 값과 같다', () => {
  assert.deepEqual(PERMISSION_CHOICES, ['ask', 'auto-edit', 'agent-default'])
  const main = readFileSync(new URL('../../server/main.go', import.meta.url), 'utf8')
  for (const p of PERMISSION_CHOICES) assert.match(main, new RegExp(`= "${p}"`), p)
})

test('meta 값: 없거나 모르면 설정 따르기', () => {
  for (const p of PERMISSION_CHOICES) assert.equal(toPermission(p), p)
  for (const x of [undefined, null, '', 'auto', 'default', 3]) assert.equal(toPermission(x), 'agent-default', String(x))
})

test('칸 이름: 설정 따르기만 에이전트 이름을 붙인다', () => {
  assert.equal(permissionKey('ask', 'codex'), 'model.askEveryTime')
  assert.equal(permissionKey('auto-edit', 'claude'), 'model.autoAllowFileEdits')
  assert.equal(permissionKey('agent-default', 'claude'), 'model.followClaudeSettings')
  assert.equal(permissionKey('agent-default', 'codex'), 'model.followCodexSettings')
  for (const a of ['auto', undefined, 'zsh']) assert.equal(permissionKey('agent-default', a), 'model.followAgentSettings', String(a))
})

test('문구 키가 7개 언어에 다 있다', () => {
  for (const lang of ['ko', 'en', 'ja', 'zh-Hans', 'zh-Hant', 'fr', 'es']) {
    const d = JSON.parse(readFileSync(new URL(`../src/i18n/${lang}.json`, import.meta.url), 'utf8'))
    for (const k of ['askEveryTime', 'autoAllowFileEdits', 'followClaudeSettings', 'followCodexSettings', 'followAgentSettings']) assert.ok(d.model[k], `${lang} ${k}`)
  }
})
