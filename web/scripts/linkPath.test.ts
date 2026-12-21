// node --test scripts/linkPath.test.ts : 연결 경로 판정(1.2.0) — 머리줄과 rtc 화면이 같은 함수를 쓴다
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { judgePath, isDirect, sameNetwork } from '../src/linkPath.ts'

test('빈 후보·모르는 값·재기 전은 모름(「연결됨」)', () => {
  assert.equal(judgePath(['', 'host']), undefined)
  assert.equal(judgePath([undefined, undefined]), undefined)
  assert.equal(judgePath(['host', 'weird']), undefined)
  assert.equal(judgePath([]), undefined)
  assert.equal(isDirect(undefined), false)
})

test('한쪽이라도 relay면 중계', () => {
  assert.equal(judgePath(['relay', 'host']), 'relay')
  assert.equal(judgePath([undefined, 'relay']), 'relay')
})

test('직접은 양쪽이 확인된 host/srflx/prflx일 때만', () => {
  assert.equal(judgePath(['host', 'host'], ['192.168.0.5', '192.168.0.9']), 'lan')
  assert.equal(judgePath(['host', 'host']), 'direct') // 주소를 모르면 같은 망이라고 하지 않는다
  assert.equal(judgePath(['srflx', 'host']), 'direct')
  assert.equal(judgePath(['prflx', 'srflx']), 'direct')
  assert.equal(isDirect('lan'), true)
  assert.equal(isDirect('relay'), false)
})

test('같은 네트워크: host/host라도 주소로 가른다(iOS R-49 a0b7e0fd와 같은 규칙)', () => {
  const lan = (l: string, r: string) => judgePath(['host', 'host'], [l, r])
  assert.equal(lan('2001:db8:1:2::10', '2400:cb00:7:8::20'), 'direct') // 공인 IPv6끼리(다른 /64)
  assert.equal(lan('2001:db8:1:2:aaaa::1', '2001:db8:1:2:bbbb::2'), 'lan') // 같은 /64
  assert.equal(lan('3c1e2f4a-9b0d-4c2e-8f11-6d7a5b2c9e01.local', '192.168.1.20'), 'lan') // .local + 사설
  assert.equal(lan('3c1e2f4a-9b0d-4c2e-8f11-6d7a5b2c9e01.local', '203.0.113.7'), 'direct') // .local + 공인
  assert.equal(lan('10.0.0.2', '172.20.1.3'), 'lan') // 사설끼리
  assert.equal(lan('172.32.0.1', '10.0.0.2'), 'direct') // 172.32는 사설 밖
  assert.equal(lan('169.254.3.4', 'fe80::1%en0'), 'lan') // 링크 로컬
  assert.equal(lan('fd12:3456::1', '::ffff:192.168.1.9'), 'lan') // ULA + IPv4 꼴 IPv6
  assert.equal(lan('203.0.113.7', '198.51.100.2'), 'direct')
  assert.equal(judgePath(['srflx', 'host'], ['192.168.0.5', '192.168.0.9']), 'direct') // host/host가 아니면 주소와 무관
  assert.equal(sameNetwork('2001:db8:1:2::1', 'not-an-ip'), false)
})
