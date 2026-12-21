// node --test scripts/proto2.test.ts : 휴대폰 채널 규약 2 공용 벡터(testdata/phone-chan2-vectors.json, 서버·iOS와 같은 파일)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { deriveBitsHex, PingCodec, pingSealAt, sha256 } from '../src/pq.ts'
import { FragAsm } from '../src/frag.ts'

type V = {
  KDF: { SsK: string; SsX: string; OfferText: string; AnswerText: string; PM: string; MP: string; PingPM: string; PingMP: string }
  PingSeal: { Dir: string; Key: string; Plain: string; Frame: string; Seq: number }[]
  PingOpen: { Dir: string; Key: string; Steps: { Frame: string; Expect: 'ok' | 'old' | 'bad'; Plain?: string }[] }[]
  FragAssemble: { Name: string; Frames: string[]; Out: string[]; Bad: string }[]
}
const v = JSON.parse(fs.readFileSync(path.resolve(import.meta.dirname, '../../testdata/phone-chan2-vectors.json'), 'utf8')) as V
const unhex = (s: string) => Uint8Array.from(s.match(/../g) ?? [], (h) => parseInt(h, 16))
const hex = (u: Uint8Array) => Array.from(u, (b) => b.toString(16).padStart(2, '0')).join('')
const enc = new TextEncoder(), dec = new TextDecoder()
const aes = (k: string) => crypto.subtle.importKey('raw', unhex(k), 'AES-GCM', false, ['encrypt', 'decrypt'])
const cat = (a: Uint8Array, b: Uint8Array) => { const o = new Uint8Array(a.length + b.length); o.set(a); o.set(b, a.length); return o }

test('KDF: rp 키 둘과 rp-ping 키 둘', async () => {
  const k = v.KDF
  const salt = cat(await sha256(enc.encode(k.OfferText)), await sha256(enc.encode(k.AnswerText)))
  const got = await deriveBitsHex(cat(unhex(k.SsK), unhex(k.SsX)), salt)
  assert.deepEqual(got, { pm: k.PM, mp: k.MP, pingPM: k.PingPM, pingMP: k.PingMP })
})

test('PingSeal: 양 방향, 정한 seq', async () => {
  assert.ok(v.PingSeal.length >= 6)
  for (const s of v.PingSeal) assert.equal(hex(await pingSealAt(await aes(s.Key), BigInt(s.Seq), enc.encode(s.Plain))), s.Frame, `${s.Dir} seq ${s.Seq}`)
})

test('PingSeal: PingCodec은 0부터 하나씩', async () => {
  const s0 = v.PingSeal.filter((s) => s.Dir === 'phone->mac').sort((a, b) => a.Seq - b.Seq)
  const key = await aes(s0[0].Key)
  const c = new PingCodec(key, key)
  for (let seq = 0; seq <= s0[s0.length - 1].Seq; seq++) {
    const want = s0.find((s) => s.Seq === seq)
    const f = await c.seal(enc.encode(want?.Plain ?? 'x'))
    if (want) assert.equal(hex(f), want.Frame)
  }
})

test('PingOpen: ok·old·bad 단계(최대 seq보다 큰 것만, 실패는 최대값을 올리지 않음)', async () => {
  for (const o of v.PingOpen) {
    const key = await aes(o.Key)
    const c = new PingCodec(key, key)
    for (const [i, st] of o.Steps.entries()) {
      const r = await c.open(unhex(st.Frame))
      assert.equal(r.ok ? 'ok' : r.why, st.Expect, `${o.Dir} ${i}단계`)
      if (r.ok) assert.equal(dec.decode(r.pt), st.Plain)
    }
  }
})

test('PingOpen: 병렬로 끝나도 같은 seq 둘은 하나만 받는다', async () => {
  const o = v.PingOpen[0]
  const key = await aes(o.Key)
  const c = new PingCodec(key, key)
  const f = unhex(o.Steps[0].Frame)
  const rs = await Promise.all([c.open(f), c.open(f)])
  assert.deepEqual(rs.map((r) => r.ok).sort(), [false, true])
})

test('FragAssemble: 정상·위반 표(server fragAsm과 같은 결과)', () => {
  assert.ok(v.FragAssemble.length >= 15)
  for (const c of v.FragAssemble) {
    const a = new FragAsm()
    const out: string[] = []
    let bad = ''
    for (const f of c.Frames) {
      const r = a.push(unhex(f))
      if (r.bad) { bad = r.bad; break }
      if (r.json) out.push(dec.decode(r.json))
    }
    assert.equal(bad, c.Bad, c.Name)
    assert.deepEqual(out, c.Out, c.Name)
  }
})
