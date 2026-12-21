// node --test scripts/peerSend.test.ts : 다른 Mac 세션에 보내기(1.2.0 ⑧)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { fromPeer, peerErrKey } from '../src/peerSend.ts'
import { listable, pickList } from '../src/pickRules.ts'
import type { Ticket } from '../src/model.ts'

test('서버 code는 문구 키로, 모르는 code·Object 속성 이름은 undefined', () => {
  assert.equal(peerErrKey('offline'), 'err_offline')
  assert.equal(peerErrKey('too-long'), 'err_tooLong')
  assert.equal(peerErrKey('peer-only'), 'err_peerOnly')
  assert.equal(peerErrKey('constructor'), undefined)
  assert.equal(peerErrKey(undefined), undefined)
})

test('다른 Mac 세션이 보낸 글은 peerMac·peerFrom이 둘 다 있을 때만', () => {
  assert.equal(fromPeer({ peerMac: 'M1', peerFrom: 'R-09' }), true)
  assert.equal(fromPeer({ peerMac: 'M1' }), false)
  assert.equal(fromPeer({}), false)
})

const tk = (o: Partial<Ticket>): Ticket => ({ id: 'X', text: 't', projectId: 'p', agent: 'claude', status: 'idle', permission: 'ask', output: [], createdAt: 1, ...o } as Ticket)
test('「있는 세션」 목록은 고른 Mac의 세션만, 끊긴 일꾼 세션은 뺀다', () => {
  const here = tk({ id: 'R-01' })
  const m2 = tk({ id: '@m2:R-03', mac: { id: 'm2', short: 'M2', name: 'Studio' } })
  const off = tk({ id: '@m2:R-04', mac: { id: 'm2', short: 'M2', name: 'Studio', off: true } })
  const m3 = tk({ id: '@m3:R-05', mac: { id: 'm3', short: 'M3', name: 'Mini' } })
  assert.deepEqual(pickList([here, m2, off, m3]).map((t) => t.id), ['R-01'])
  assert.deepEqual(pickList([here, m2, off, m3], 'm2').map((t) => t.id), ['@m2:R-03'])
  assert.equal(listable(off, 'm2'), false)
})
