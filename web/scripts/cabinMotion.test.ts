// cd web && node --test scripts/cabinMotion.test.ts
import assert from 'node:assert/strict'
import test from 'node:test'
import { cabinFrame } from '../src/cabinMotion.ts'

test('다섯 동작을 4.8초씩 재생하고 기본 자세로 돌아와 쉰다', () => {
  for (const dark of [false, true]) {
    const frame = (ms: number) => cabinFrame(ms, dark)
    const base = frame(0).svg
    assert.ok(base.includes(dark ? '#ecebe6' : '#17191b'))
    const poses = new Set()
    for (let start = 0; start < 45000; start += 9000) {
      const mid = frame(start + 2400)
      assert.equal(mid.delay, 1000 / 12)
      assert.notEqual(mid.svg, base)
      poses.add(mid.svg)
      assert.deepEqual(frame(start + 4800), { svg: base, delay: 4200 })
      assert.deepEqual(frame(start + 8999), { svg: base, delay: 1 })
      assert.deepEqual(frame(start + 2400 + 45000), mid)
    }
    assert.equal(poses.size, 5)
    assert.match(frame(2400).svg, /M110,70 h6/)
    assert.match(frame(20400).svg, /translate\(0 -8\)/)
    assert.match(frame(29400).svg, /M110,72 q3,2 6,0/)
    assert.match(frame(38400).svg, /M114,88 q5,3.5 9,0/)
  }
})

test('좌우로 걷는 동안 양발을 번갈아 든다', () => {
  const walk = (ms: number) => cabinFrame(9000 + ms, false).svg
  assert.match(walk(1200), /^<g transform="translate\(48 0\)/)
  assert.match(walk(3600), /^<g transform="translate\(-48 0\)/)
  assert.match(walk(150), /M108,239 Q[^"]+,282".*M132,239 Q[^"]+,272\./)
  assert.match(walk(450), /M108,239 Q[^"]+,273\..*M132,239 Q[^"]+,282"/)
})

test('표를 두 손 사이로 옮겨도 22×15를 유지한다', () => {
  const centers = new Set()
  for (let ms = 0; ms < 4800; ms += 40) {
    const svg = cabinFrame(27000 + ms, false).svg
    const path = svg.match(/M([\d.]+),([\d.]+) H([\d.]+) V[\d.]+ A2\.4,2\.4 [^"]+? V([\d.]+) H/)
    assert.ok(path)
    const [, x, y, right, bottom] = path.map(Number)
    assert.ok(Math.abs(right - x - 22) < 1e-6)
    assert.ok(Math.abs(bottom - y - 15) < 1e-6)
    centers.add(y + 7.5)
    if (ms === 2400) assert.equal(x + 11, 120)
  }
  assert.ok(centers.size > 10)
})
