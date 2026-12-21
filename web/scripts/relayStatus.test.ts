import assert from 'node:assert/strict'
import { test } from 'node:test'
import { relayStatus } from '../src/relayStatus.ts'

const paid = { tier: 'paid', used: 0, limit: 10_000_000_000, month: '2026-12', throttle: false }
test('구독 상태와 날짜는 사용량 소진 여부와 무관하다', () => {
  for (const tier of ['paid', 'exhausted']) {
    for (const [state, key] of [['renewing','renewsOn'], ['ending','endsOn'], ['active','periodEnd']] as const) {
      const r = { ...paid, tier, subscription: { state, until: 100 } }
      assert.deepEqual(relayStatus(r, 99), { key: 'license.' + key, until: 100 })
      assert.deepEqual(relayStatus(r, 100), { key: 'license.recheck' })
    }
  }
})
test('갱신 대기·구버전·미확인 응답은 날짜를 만들지 않는다', () => {
  assert.deepEqual(relayStatus(paid), { key: 'license.subscribed' })
  assert.deepEqual(relayStatus({ ...paid, subscription: { state: 'processing' } }), { key: 'license.processing' })
  for (const tier of ['free','complimentary','licensed','unavailable']) {
    assert.equal(relayStatus({ ...paid, tier }), undefined)
  }
})
