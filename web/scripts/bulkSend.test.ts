// node --test scripts/bulkSend.test.ts : 대기 메시지 「모두 보내기」 순서와 중간 멈춤
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { bulkOrder, sendInOrder } from '../src/bulkSend.ts'

const gone = (e: unknown) => (e as { status?: number }).status === 404

test('차례: 보내기 전 확인 건만, 받은 때 오래된 것부터(같으면 원래 순서)', () => {
  const items = [
    { id: 'c', at: '2026-12-10T23:03:00Z' },
    { id: 'auto', at: '2026-12-10T23:00:00Z', auto: true },
    { id: 'a', at: '2026-12-10T23:01:00Z' },
    { id: 'b1', at: '2026-12-10T23:02:00Z' },
    { id: 'b2', at: '2026-12-10T23:02:00Z' },
  ]
  assert.deepEqual(bulkOrder(items).map((m) => m.id), ['a', 'b1', 'b2', 'c'])
})

test('하나씩 차례로: 앞 것이 끝난 뒤 다음을 보낸다', async () => {
  const log: string[] = []
  let inFlight = 0
  const steps: string[] = []
  const r = await sendInOrder(['a', 'b', 'c'], async (id) => {
    inFlight++; assert.equal(inFlight, 1, '동시에 둘을 보내지 않는다')
    log.push(`start ${id}`); await new Promise((ok) => setTimeout(ok, 5)); log.push(`end ${id}`); inFlight--
  }, gone, (d, n) => steps.push(`${d}/${n}`))
  assert.deepEqual(log, ['start a', 'end a', 'start b', 'end b', 'start c', 'end c'])
  assert.deepEqual(steps, ['1/3', '2/3', '3/3'])
  assert.deepEqual(r, { sent: 3, skipped: 0, left: 0 })
})

test('중간 실패(409)면 거기서 멈추고 남은 건수를 돌려준다', async () => {
  const tried: string[] = []
  const err = Object.assign(new Error('치던 글'), { status: 409 })
  const r = await sendInOrder(['a', 'b', 'c', 'd'], async (id) => { tried.push(id); if (id === 'b') throw err }, gone)
  assert.deepEqual(tried, ['a', 'b'])
  assert.equal(r.sent, 1)
  assert.equal(r.failedId, 'b')
  assert.equal(r.left, 3) // b·c·d
  assert.equal(r.error, err)
})

test('이미 처리된 건(404)은 건너뛰고 이어 간다', async () => {
  const tried: string[] = []
  const r = await sendInOrder(['a', 'b', 'c'], async (id) => { tried.push(id); if (id === 'a') throw Object.assign(new Error('이미 처리'), { status: 404 }) }, gone)
  assert.deepEqual(tried, ['a', 'b', 'c'])
  assert.deepEqual(r, { sent: 2, skipped: 1, left: 0 })
})
