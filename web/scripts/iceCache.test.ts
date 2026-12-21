// node --test scripts/iceCache.test.ts : TURN 자격 보관(12/10, edge TURN_TTL 4시간인데 12시간 보관하던 것)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { ICE_MARGIN_MS, iceAfterOpenFail, iceFresh, iceKeep } from '../src/iceCache.ts'

test('TURN 자격: 응답 ttl − 10분까지만 쓰고, 채널 못 연 실패는 받은 지 10분 넘었을 때만 버린다', () => {
  const c = iceKeep(['turn'], 0, 4 * 3600)
  assert.equal(c.until, 4 * 3600_000 - ICE_MARGIN_MS)
  assert.ok(iceFresh(c, c.until - 1)); assert.ok(!iceFresh(c, c.until)); assert.ok(!iceFresh(null, 0))
  assert.equal(iceKeep([], 0).until, 4 * 3600_000 - ICE_MARGIN_MS) // ttl 없는 옛 edge
  assert.equal(iceKeep([], 0, 60).until, 0) // 10분보다 짧으면 보관하지 않음
  assert.equal(iceAfterOpenFail(c, ICE_MARGIN_MS), c) // 막 받은 것은 그대로(한도 48)
  assert.equal(iceAfterOpenFail(c, ICE_MARGIN_MS + 1), null)
  assert.equal(iceAfterOpenFail(null, 0), null)
})
