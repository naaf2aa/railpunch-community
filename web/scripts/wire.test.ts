// node --test scripts/wire.test.ts : 규약 2 Wire 받기(복호 → 'f' 모으기 → 처리기). 실제 0xE1 프레임으로 본다
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { Codec } from '../src/pq.ts'
import { Wire } from '../src/wire.ts'

const enc = new TextEncoder()
const key = () => crypto.subtle.generateKey({ name: 'AES-GCM', length: 256 }, false, ['encrypt', 'decrypt'])
const frag = (mid: number, total: number, off: number, data: string) => {
  const d = enc.encode(data), f = new Uint8Array(13 + d.length)
  f[0] = 0x66
  const v = new DataView(f.buffer)
  v.setUint32(1, mid); v.setUint32(5, total); v.setUint32(9, off)
  f.set(d, 13)
  return f
}
const out = (id: string, s: string) => { const i = enc.encode(id), d = enc.encode(s), f = new Uint8Array(10 + i.length + d.length); f[0] = 0x6f; f[1] = i.length; f.set(i, 2); new DataView(f.buffer).setBigUint64(2 + i.length, BigInt(d.length)); f.set(d, 10 + i.length); return f }

async function pair() {
  const pm = await key(), mp = await key()
  const mac = new Codec(mp, pm) // Mac: mac->phone으로 보낸다
  const log: string[] = []
  let rx = 0
  const dc = { readyState: 'open', send() {} } as unknown as RTCDataChannel
  const w = new Wire(dc, new Codec(pm, mp), {
    text: (m) => log.push(`text ${JSON.stringify(m)}`),
    bin: (b) => log.push(`bin ${b[0].toString(16)}`),
    fail: (why) => log.push(`fail ${why}`),
    rx: () => { rx++ },
  })
  const feed = async (pts: Uint8Array[]) => {
    for (const pt of pts) w.receive({ data: (await mac.seal(pt)).slice().buffer } as MessageEvent)
    await new Promise((ok) => setTimeout(ok, 20))
  }
  return { log, rx: () => rx, feed }
}

test('조각 사이에 JSON·출력이 끼어도 모아서 넘기고, 조각마다 rx', async () => {
  const p = await pair()
  const json = '{"t":"res","id":1,"body":"abcdef"}'
  await p.feed([frag(1, json.length, 0, json.slice(0, 10)), enc.encode('{"t":"tick"}'), out('s1', 'hi'), frag(1, json.length, 10, json.slice(10))])
  assert.deepEqual(p.log, ['text {"t":"tick"}', 'bin 6f', `text ${json}`])
  assert.equal(p.rx(), 4) // 다 모이기 전 조각에도 살아 있음이 오른다
})

test('규약 위반 조각이면 끊는다(그 뒤는 받지 않음)', async () => {
  const p = await pair()
  await p.feed([frag(1, 20, 0, '{"t":'), frag(1, 20, 7, 'x'), enc.encode('{"t":"tick"}')])
  assert.deepEqual(p.log, ['fail frag: off'])
})

test('caps 없는 옛 흐름(조각 없음)은 그대로', async () => {
  const p = await pair()
  await p.feed([enc.encode('{"t":"pong","ts":1}'), out('s', 'x')])
  assert.deepEqual(p.log, ['text {"t":"pong","ts":1}', 'bin 6f'])
  assert.equal(p.rx(), 2)
})
