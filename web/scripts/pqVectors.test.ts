// node --test scripts/pqVectors.test.ts : rp-pq1·pushseal 공용 벡터(testdata/pq/vectors.json, 서버 server/pq_vectors_test.go가 만듦. iOS·Android와 같은 파일)
// 제품 코드 src/pq.ts(newKex·tOffer·tAnswer·sharedInput·deriveBitsHex·finishKex·Codec)와 public/sw.js(openPush)를 그대로 부른다.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import vm from 'node:vm'
import { x25519 } from '@noble/curves/ed25519.js'
import { ml_kem768 } from '@noble/post-quantum/ml-kem.js'
import { Codec, deriveBitsHex, finishKex, fromB64, newKex, sha256, sharedInput, tAnswer, tOffer, toB64 } from '../src/pq.ts'

type Frame = { Dir: 'mac->phone' | 'phone->mac'; Seq: number; Plain: string; Frame: string }
type Case = {
  Name: string; Seed: string; EK: string; EKSha256: string; M: string; CT: string; SsK: string
  PhoneXPriv: string; PhoneXPub: string; MacXPriv: string; MacXPub: string; SsX: string
  OfferKex: { v: number; x: string; k: string }; AnswerKex: { v: number; x: string; c: string }
  TS: number; OfferSDP: string; AnswerSDP: string; OfferText: string; AnswerText: string; OfferTextSha256: string; AnswerTextSha256: string
  IKM: string; Salt: string; PM: string; MP: string; PingPM: string; PingMP: string; Frames: Frame[]
}
type Inner = { title: string; body: string; ticket?: string; kind?: string; ans?: string; askId?: string }
type Push = { Name: string; Key: string; Kid: number; Tag: string; AAD: string; Nonce: string; Inner: string; E: string; Want: Inner }
const v = JSON.parse(fs.readFileSync(path.resolve(import.meta.dirname, '../../testdata/pq/vectors.json'), 'utf8')) as { Cases: Case[]; Push: Push[] }

const unhex = (s: string) => Uint8Array.from(s.match(/../g) ?? [], (h) => parseInt(h, 16))
const hex = (u: Uint8Array) => Array.from(u, (b) => b.toString(16).padStart(2, '0')).join('')
const enc = new TextEncoder()
const aes = (k: Uint8Array) => crypto.subtle.importKey('raw', k as BufferSource, 'AES-GCM', false, ['encrypt', 'decrypt'])

test('벡터 파일 모양', () => {
  assert.ok(v.Cases.length >= 2 && v.Push.length >= 3)
  for (const c of v.Cases) assert.equal(c.Frames.length, 6, c.Name)
})

for (const c of v.Cases) {
  test(`① seed→ek, ② 고정 m 캡슐·풀기: ${c.Name}`, () => {
    const kp = ml_kem768.keygen(unhex(c.Seed))
    assert.equal(hex(kp.publicKey), c.EK)
    const { cipherText, sharedSecret } = ml_kem768.encapsulate(kp.publicKey, unhex(c.M))
    assert.equal(hex(cipherText), c.CT)
    assert.equal(hex(sharedSecret), c.SsK)
    assert.equal(hex(ml_kem768.decapsulate(unhex(c.CT), kp.secretKey)), c.SsK)
  })

  test(`③ X25519·④ 서명 문장: ${c.Name}`, async () => {
    assert.equal(hex(x25519.getPublicKey(unhex(c.PhoneXPriv))), c.PhoneXPub)
    assert.equal(hex(x25519.getPublicKey(unhex(c.MacXPriv))), c.MacXPub)
    assert.equal(hex(x25519.getSharedSecret(unhex(c.MacXPriv), unhex(c.PhoneXPub))), c.SsX)
    // 제품 newKex(시험 seed·xPriv)가 offer kex 문자열을 그대로 낸다
    const kex = await newKex({ seed: unhex(c.Seed), xPriv: unhex(c.PhoneXPriv) })
    assert.equal(kex.x, c.OfferKex.x)
    assert.equal(kex.k, c.OfferKex.k)
    assert.equal(c.AnswerKex.x, toB64(unhex(c.MacXPub)))
    assert.equal(c.AnswerKex.c, toB64(unhex(c.CT)))
    const tOff = tOffer(c.TS, kex.x, kex.k, c.OfferSDP)
    assert.equal(tOff, c.OfferText)
    assert.equal(hex(await sha256(enc.encode(tOff))), c.OfferTextSha256)
    const tAns = tAnswer(toB64(unhex(c.OfferTextSha256)), c.AnswerKex.x, c.AnswerKex.c, c.AnswerSDP)
    assert.equal(tAns, c.AnswerText)
    assert.equal(hex(await sha256(enc.encode(tAns))), c.AnswerTextSha256)
  })

  test(`⑤ HKDF 방향별 키(rp·rp-ping): ${c.Name}`, async () => {
    const kex = await newKex({ seed: unhex(c.Seed), xPriv: unhex(c.PhoneXPriv) })
    const s = await sharedInput(kex, c.AnswerKex, c.OfferText, c.AnswerText)
    assert.equal(hex(s.ssK), c.SsK)
    assert.equal(hex(s.ssX), c.SsX)
    assert.equal(hex(s.ikm), c.IKM)
    assert.equal(hex(s.salt), c.Salt)
    assert.deepEqual(await deriveBitsHex(s.ikm, s.salt), { pm: c.PM, mp: c.MP, pingPM: c.PingPM, pingMP: c.PingMP })
  })

  test(`⑥ seq 0·1·2 프레임(Codec 봉인 바이트·finishKex로 열기): ${c.Name}`, async () => {
    const fr = (d: Frame['Dir']) => c.Frames.filter((f) => f.Dir === d).sort((a, b) => a.Seq - b.Seq)
    // 휴대폰 봉인: 키 바이트로 만든 Codec이 같은 바이트를 낸다
    const pm = await aes(unhex(c.PM)), mp = await aes(unhex(c.MP))
    const phone = new Codec(pm, mp)
    for (const f of fr('phone->mac')) assert.equal(hex(await phone.seal(unhex(f.Plain))), f.Frame, `phone seq ${f.Seq}`)
    const mac = new Codec(mp, pm)
    for (const f of fr('mac->phone')) assert.equal(hex(await mac.seal(unhex(f.Plain))), f.Frame, `mac seq ${f.Seq}`)
    // 실제 연결 경로: finishKex(꺼낼 수 없는 키)로 Mac 프레임을 열고, 휴대폰 프레임을 같은 바이트로 봉인한다
    const kex = await newKex({ seed: unhex(c.Seed), xPriv: unhex(c.PhoneXPriv) })
    const live = await finishKex(kex, c.AnswerKex, c.OfferText, c.AnswerText)
    for (const f of fr('mac->phone')) assert.equal(hex(await live.open(unhex(f.Frame))), f.Plain, `open mac seq ${f.Seq}`)
    for (const f of fr('phone->mac')) assert.equal(hex(await live.seal(unhex(f.Plain))), f.Frame, `live phone seq ${f.Seq}`)
  })
}

// ⑦ pushseal: 서비스 워커(public/sw.js)의 openPush를 vm에서 꺼내 그대로 부른다(sw.test.ts와 같은 방식)
const ctx = vm.createContext({ self: { addEventListener() {} }, crypto, TextEncoder, TextDecoder, atob, indexedDB: undefined, console })
vm.runInContext(fs.readFileSync(new URL('../public/sw.js', import.meta.url), 'utf8') + '\nthis.openPush = openPush', ctx)
const openPush = ctx.openPush as (m: unknown, getKey: (kid: number) => Promise<CryptoKey | null>) => Promise<Inner | null>

for (const p of v.Push) {
  test(`⑦ pushseal: ${p.Name}`, async () => {
    const key = await aes(fromB64(p.Key))
    assert.equal(p.AAD, `railpunch-push1\n${p.Kid}\n${p.Tag}`)
    // 같은 nonce로 감싸면 같은 바이트(GCM은 결정적)
    const e = new Uint8Array(await crypto.subtle.encrypt({ name: 'AES-GCM', iv: fromB64(p.Nonce) as BufferSource, additionalData: enc.encode(p.AAD) }, key, enc.encode(p.Inner)))
    assert.equal(toB64(e), p.E)
    const m = { v: 1, kid: p.Kid, tag: p.Tag, n: p.Nonce, e: p.E }
    const got = await openPush(m, async (kid) => (kid === p.Kid ? key : null))
    assert.deepEqual({ ...got }, p.Want)
    // tag가 다르면(AAD 어긋남) 풀리지 않는다
    assert.equal(await openPush({ ...m, tag: p.Tag + 'x' }, async () => key), null)
  })
}
