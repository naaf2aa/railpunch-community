// node --test scripts/rtcRetry.test.ts : 다시 잇기 타이머(12/10 LTE↔5G 때 예전 타이머가 열린 연결을 다시 붙이던 것)
import { test, mock } from 'node:test'
import assert from 'node:assert/strict'
import { pingStale, RetryTimer, rxDead } from '../src/rtcRetry.ts'

test('다시 잇기: 열려 있으면 안 부르고, 새로 걸거나 지우면 예전 것은 안 터진다', () => {
  mock.timers.enable({ apis: ['setTimeout'] })
  let open = false, calls = 0
  const r = new RetryTimer(() => open)
  r.arm(1000, () => calls++); open = true; mock.timers.tick(1000); assert.equal(calls, 0) // 그새 열림
  open = false; r.arm(1000, () => calls++); r.arm(4000, () => calls++); mock.timers.tick(1000); assert.equal(calls, 0) // 예전 것 지움
  mock.timers.tick(3000); assert.equal(calls, 1)
  r.arm(1000, () => calls++); r.clear(); mock.timers.tick(5000); assert.equal(calls, 1) // 성공·stop
  mock.timers.reset()
})

test('무응답: 마지막 받음(pong이 아니어도) 5초 넘으면 끊김, 0은 아직 모름', () => {
  assert.equal(rxDead(1000, 6000), false) // 큰 자료를 1초에 받았고 pong은 줄 서 있음 → 5초째는 아직 살아 있음
  assert.equal(rxDead(1000, 6001), true)
  assert.equal(rxDead(0, 99999), false)
})

test('무응답: 전송 바이트가 늘고 있으면 30초까지 기다리고, 안 늘면 5초에 끊는다', () => {
  assert.equal(rxDead(1000, 8000, true), false) // 큰 응답이 오는 중(7초째)
  assert.equal(rxDead(1000, 31000, true), false)
  assert.equal(rxDead(1000, 31001, true), true) // 상한 30초
  assert.equal(rxDead(1000, 6001, false), true) // 바이트 증가 0이면 지금처럼 5초
  assert.equal(rxDead(0, 99999, true), false)
})

test('규약 2: rp-ping pong도 살아 있음, 그러나 rp가 30초 조용하면 끊김', () => {
  assert.equal(rxDead(1000, 9000, false, 8000), false) // rp 8초 조용, pong 1초 전
  assert.equal(rxDead(1000, 9000, false, 3000), true) // pong도 6초 전
  assert.equal(rxDead(1000, 31001, false, 31000), true) // pong이 와도 rp 30초 상한
  assert.equal(rxDead(1000, 31000, false, 31000), false)
  assert.equal(rxDead(1000, 9000, true, 0), false) // grew는 예전처럼 30초까지
  assert.equal(rxDead(0, 99999, false, 99999), false) // 아직 모름
})

test('규약 2: rp-ping pong이 4초 없으면 rp ping으로 돌아간다(켠 때부터 셈)', () => {
  assert.equal(pingStale(0, 0, 99999), false) // ping1 아님
  assert.equal(pingStale(1000, 0, 5000), false)
  assert.equal(pingStale(1000, 0, 5001), true)
  assert.equal(pingStale(1000, 6000, 9000), false)
  assert.equal(pingStale(1000, 6000, 10001), true)
})
