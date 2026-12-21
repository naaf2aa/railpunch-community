// node --test scripts/projectRemove.test.ts : 프로젝트 목록에서 빼기(1.2.0)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { blockers, removeFail, reopenGone, shortList } from '../src/projectRemove.ts'

const tk = (id: string, projectId: string, status: string, mac?: object) => ({ id, projectId, status, mac }) as never

test('막는 세션: 이 Mac·이 프로젝트·끝나지 않은 것 + 서버 번호(목록에서 끝난 것은 뺌)', () => {
  const list = [tk('A-1', 'a', 'running'), tk('A-2', 'a', 'done'), tk('B-1', 'b', 'needs'), tk('A-3', 'a', 'idle', { id: 'm2' })]
  assert.deepEqual(blockers('a', list), ['A-1'])
  assert.deepEqual(blockers('a', list, ['A-1', 'A-9', 'A-2']), ['A-1', 'A-9'])
  assert.deepEqual(blockers('a', [tk('A-1', 'a', 'done')], ['A-1']), []) // 창이 열린 동안 끝나면 풀림
})

test('7개가 넘으면 앞 6개 + 외 N개', () => {
  assert.deepEqual(shortList(['1', '2', '3', '4', '5', '6', '7']), { shown: ['1', '2', '3', '4', '5', '6', '7'], more: 0 })
  assert.deepEqual(shortList(['1', '2', '3', '4', '5', '6', '7', '8', '9']), { shown: ['1', '2', '3', '4', '5', '6'], more: 3 })
})

test('409 has-sessions만 막힘으로', () => {
  assert.deepEqual(removeFail({ code: 'has-sessions', sessions: ['R-03', 7, 'R-07'] }), { blocked: ['R-03', 'R-07'] })
  assert.equal(removeFail({ code: 'default' }), null)
  assert.equal(removeFail(undefined), null)
})

test('다시 열기 끄기: 뺀 것으로 알려졌거나 받은 목록에 없음(목록을 아직 못 받았으면 켜 둠)', () => {
  const none = () => undefined
  assert.equal(reopenGone('x', [{ id: 'default' }], none), false)
  assert.equal(reopenGone('x', [{ id: 'default' }], (id) => (id === 'x' ? {} : undefined)), true)
  assert.equal(reopenGone('x', [{ id: 'default' }, { id: 'a' }], none), true)
  assert.equal(reopenGone('a', [{ id: 'default' }, { id: 'a' }], none), false)
  assert.equal(reopenGone('', [{ id: 'default' }, { id: 'a' }], none), false)
})
