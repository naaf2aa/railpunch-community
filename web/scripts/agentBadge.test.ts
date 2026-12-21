// node --test scripts/agentBadge.test.ts : 에이전트 배지 글자·색(W71)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { agentText, badgeText, badgeTone, taskName, titlePatch } from '../src/agentBadge.ts'

test('알려진 에이전트', () => {
  assert.equal(badgeText('claude'), 'CC')
  assert.equal(badgeText('codex'), 'CDX')
  assert.equal(badgeText('zsh'), 'ZSH')
  assert.equal(badgeText('bash'), 'BASH')
})

test('그 밖의 셸: 4글자까지, 넘으면 앞 3글자, 모르면 SH', () => {
  assert.equal(badgeText('fish'), 'FISH')
  assert.equal(badgeText('nu'), 'NU')
  assert.equal(badgeText('pwsh'), 'PWSH')
  assert.equal(badgeText('/usr/local/bin/xonsh'), 'XON')
  assert.equal(badgeText('-zsh'), 'ZSH')
  assert.equal(badgeText('shell'), 'SH')
  assert.equal(badgeText(''), 'SH')
  assert.equal(badgeText(undefined), 'SH')
})

test('색: CC 주황, CDX 파랑, zsh·bash 잉크, 나머지 회색', () => {
  assert.equal(badgeTone('claude'), 'cc')
  assert.equal(badgeTone('codex'), 'cdx')
  assert.equal(badgeTone('zsh'), 'ink')
  assert.equal(badgeTone('/bin/bash'), 'ink')
  assert.equal(badgeTone('fish'), 'etc')
  assert.equal(badgeTone('shell'), 'etc')
})

test('12/12 카드 에이전트 글자: Claude·Codex, 셸은 실행 파일 이름, 모르면 빈 글자', () => {
  assert.equal(agentText('claude'), 'Claude')
  assert.equal(agentText('codex'), 'Codex')
  assert.equal(agentText('zsh'), 'zsh')
  assert.equal(agentText('/bin/bash'), 'bash')
  assert.equal(agentText('shell'), '')
  assert.equal(agentText(undefined), '')
})

test('12/12 작업명: 세션 이름, 없거나 빈칸이면 요청 글', () => {
  assert.equal(taskName({ sessionName: '사진 압축', text: '사진을 줄여 줘' }), '사진 압축')
  assert.equal(taskName({ sessionName: '  ', text: '사진을 줄여 줘' }), '사진을 줄여 줘')
  assert.equal(taskName({ text: '사진을 줄여 줘' }), '사진을 줄여 줘')
})

test('직접 바꾼 티켓 이름은 뒤늦게 받은 세션 이름보다 우선하고 복원하면 다시 따른다', () => {
  const t = { sessionName: '자동 이름', text: '새 이름', request: '처음 요청' }
  assert.equal(taskName(t), '새 이름')
  assert.equal(taskName({ ...t, sessionName: '다른 이름' }), '새 이름')
  assert.equal(taskName({ ...t, request: '' }), '새 이름')
  assert.equal(taskName({ ...t, text: t.request }), '자동 이름')
})

test('다른 창의 이름 변경·복원을 따라가고 저장 전에 시작한 조회는 무시한다', () => {
  const old = { text: '원문' }
  const first = { text: '하나', request: '원문' }
  const second = { text: '둘', request: '원문' }
  const reset = { text: '원문', request: '원문' }
  assert.deepEqual(titlePatch(old, old, first), first)
  assert.deepEqual(titlePatch(first, first, second), second)
  assert.deepEqual(titlePatch(second, second, reset), reset)
  assert.equal(titlePatch(first, second, first), null)
  assert.equal(titlePatch(first, first, first), null)
  assert.equal(titlePatch(first, first, old), null)
})
