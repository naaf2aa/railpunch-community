// node --test scripts/hostOS.test.ts : 호스트 OS로 셸 선택지·문구 정하기(R35 B7)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { agentChoicesOf, defaultShellOf, hostNameOf, hostOSOf } from '../src/hostOS.ts'

test('서버 os가 먼저, 없으면 빌드 속성, 둘 다 없으면 Mac', () => {
  assert.equal(hostOSOf('windows', undefined), 'windows')
  assert.equal(hostOSOf('linux', 'windows'), 'linux') // 서버 값이 빌드 속성보다 앞선다
  assert.equal(hostOSOf('darwin', 'linux'), 'mac')
  assert.equal(hostOSOf(undefined, 'windows'), 'windows') // 옛 서버 + 시험판 빌드
  assert.equal(hostOSOf(undefined, undefined), 'mac') // 옛 서버 + Mac·app.railpun.ch 화면
  assert.equal(hostOSOf('freebsd', ''), 'mac') // 모르는 값은 무시
  assert.equal(hostOSOf(42, 'linux'), 'linux')
})

test('OS마다 셸 선택지·기본 셸·이름', () => {
  assert.deepEqual(agentChoicesOf('windows'), ['claude', 'codex', 'shell'])
  assert.deepEqual(agentChoicesOf('linux'), ['claude', 'codex', 'shell', 'bash'])
  assert.deepEqual(agentChoicesOf('mac'), ['claude', 'codex', 'zsh', 'bash'])
  assert.equal(defaultShellOf('mac'), 'zsh')
  assert.equal(defaultShellOf('windows'), 'shell')
  assert.equal(defaultShellOf('linux'), 'shell')
  assert.ok(agentChoicesOf('windows').includes(defaultShellOf('windows')))
  assert.ok(agentChoicesOf('linux').includes(defaultShellOf('linux')))
  assert.equal(hostNameOf('mac'), '') // Mac은 기존 「이 Mac」 문구
  assert.equal(hostNameOf('windows'), 'Windows')
  assert.equal(hostNameOf('linux'), 'Linux')
})

test('model은 /api/me os를 setMe에서 반영하고, 옛 상수는 남지 않는다', () => {
  const model = readFileSync(new URL('../src/model.ts', import.meta.url), 'utf8')
  assert.match(model, /export function setMe\(m: Me\) \{ ME = m; applyHostOS\(hostOSOf\(m\.os, builtOS\)\)/)
  assert.match(model, /os\?: string \}/)
  const server = readFileSync(new URL('../../server/personal.go', import.meta.url), 'utf8')
  assert.match(server, /"os": runtime\.GOOS/)
  for (const f of ['App.tsx', 'Easy.tsx', 'QuickRequest.tsx', 'Terminal.tsx', 'remote/RemoteEdit.tsx', 'model.ts']) {
    const src = readFileSync(new URL(`../src/${f}`, import.meta.url), 'utf8')
    assert.doesNotMatch(src, /PREVIEW_HOST|AGENT_CHOICES|DEFAULT_SHELL/, f)
  }
})
