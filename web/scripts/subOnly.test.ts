// node --test scripts/subOnly.test.ts : 서브에이전트만 일하는 중(1.2.0)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { subLineN, subOnlyN } from '../src/subOnly.ts'

test('subOnly이고 일하는 중일 때만 서브에이전트 수, 그 밖엔 0', () => {
  assert.equal(subOnlyN({ status: 'running', subOnly: true, subagents: { running: 2 } }), 2)
  assert.equal(subOnlyN({ status: 'running', subOnly: true }), 0)
  assert.equal(subOnlyN({ status: 'running', subagents: { running: 2 } }), 0) // 본 세션이 일하면 보통 아이콘
  assert.equal(subOnlyN({ status: 'idle', subOnly: true, subagents: { running: 1 } }), 0)
})

test('보낸 세션 안내 줄: 보낸 표시가 있을 때만, 서브에이전트 수를 따라 줄고 0이면 사라짐', () => {
  assert.equal(subLineN(undefined, { subagents: { running: 2 } }), 0)
  assert.equal(subLineN(3, undefined), 3) // 디스패처 subRunning(아직 목록 갱신 전)
  assert.equal(subLineN(3, { subagents: { running: 1 } }), 1)
  assert.equal(subLineN(3, { subagents: { running: 0 } }), 0)
})
