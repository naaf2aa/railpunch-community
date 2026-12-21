// node --test scripts/pq.test.ts : rp-pq1 고정 seed 시험 값(설계 문서 v1 9절·v2 6번)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { Codec, deriveBitsHex, deriveKeys, newKex, sharedInput, sha256, tAnswer, tOffer, toB64 } from '../src/pq.ts'

const fill = (b: number, n: number) => new Uint8Array(n).fill(b)
const hex = (u: Uint8Array) => Array.from(u, (b) => b.toString(16).padStart(2, '0')).join('')
const unhex = (s: string) => Uint8Array.from(s.match(/../g)!, (h) => parseInt(h, 16))
const enc = new TextEncoder()

const CT = '+1Q4yH3xL+R/K7T+LgA2hjveAK5D+42+hUF8nzhra0shdeE35Hn9lBzYUYoC4l7is4+VqZlKNouVMwTssFspD50HJqOmB6W5Ni59Dbt8rhp3mC0CbOhcO08x0tpz7mX/sw6bhL+a7E+wgrcuAAZk3OiXNK5Q0o0fSn6m0IpJYxaFBWXldpk2cWZbn7ACHK0wZ0XoDuVwjkt9fMhDz6KHA3X9QZL64Q4YHXUNtc9aQaFD+a/rwRQkPddbIh95OX1M8lp/H9UoQbu+50cS/TQQIhBRieaZaCg88vYGm5aU5sMweE/dbD0QGfbU3usSGtICF8eHWECZ4X7OvXZTeHF8y6XAkvU9zMMvs7Xzl20nPfm2rAWorC8/Y6wYxnPfjFkwoCccNNbOvqOjbedOjNybP473tPjuD7oPPLQ1mYM/5Lbp5DPNvit7fytxa3MYI35KdQIoZZiTFxQc8j8QF928zlFK95Ll+we58nnKGFZa95DMznT0g7GOwB2UGjoUdhZubviVcbTqWphHK2erfLmGb1R1GpjH6aSdHUNBywcplpMyM+wtt3rtsLM/8intKcrkF/eBUKdi69DB7POvNsf2JmAYgS6alYGYb8wd5LQshObNMF8zaA868W/IPiRxdSdFONg+c+Pwcc0PXLJn/+HEXxahHRoCh6BBMLf8XO1bDXqGTF37vLVsOUpJfM8qXyauPZOkPrLNWF4lN4Rrwt7hnZHDPcGOW9zHrKyYVGJbEyLBCFcDSzQtriuZ71iMdgBstGAPnEHrJe5P8vLPbASvv5NcEz1B1/Ia2d0Q1tIg8l4JtToH1pgesROI8QDfUX3FqUQChYXgRM/dbH6fDT2uIuFANvN4ZttdqDm5uQt7ct917co12bVuCbgppDQo6BJOEs75u3iUU/Gyaoi/G8DPvjUnxlExnh4IE2pHWvzKEe4JCKKjy2CMH9arDIO/ucGSp98lY+74LAJFQVPviqw0xbXptM7sXNPw0CaQaNCa15+Wfpnys2nTTNOIJ2VsSdJO7OoN+87kjdoW17pkGP2m/VHXRRrqtq4/W/fz3yvpDJaQdtlqLlX2lXOkTdezY1/GOCHgu6XAFCAnAzuqyJE5vCHnuAMnRZN+zCiOW2jLspNnrPoZaD1wvK780HgJ9C1aG/4qRxW4L5iNuhFsKtFxHLjRx61OkeW1sMCYkJdrTmxBCUEqK4oFR+nWOU/xIBGc70OF5Lj+GgMbfqtUNl/gmJh+ZRrgsNvNmA2Qdx/wu51de5W6Qe1DqD7fitrVas/37CWA6xKs3GAots/UMGQKy3ct/WrA9ygrOlSJr/UR8vl9IYuCCELQdTu84MAwoRHGpRHk82rcKOM2wdAKrD9+3fuifl3r67KTIBjaOL5YnWAzxWRQlZs09MseyTO/iMC/yEyMQ976ZD5gmQThZRcddTYzxhd9qoPpX7pupxcbk2U='
const MAC_X = 'D6poTtKIZ7l/Smot7l34zpdOdrcBjj8iocTPJnhXDyA='
const TS = 1765000000000
const OFFER_SDP = 'v=0\r\no=- offer\r\n'
const ANSWER_SDP = 'v=0\r\no=- answer\r\n'

async function setup() {
  const kex = await newKex({ seed: fill(0x01, 64), xPriv: fill(0x11, 32) })
  const tOff = tOffer(TS, kex.x, kex.k, OFFER_SDP)
  const hOffB64 = toB64(await sha256(enc.encode(tOff)))
  const tAns = tAnswer(hOffB64, MAC_X, CT, ANSWER_SDP)
  return { kex, tOff, tAns, hOffB64 }
}

test('휴대폰 키·서명 문장·공유값·방향별 키가 시험 값과 같다', async () => {
  const { kex, tOff, tAns, hOffB64 } = await setup()
  assert.equal(kex.x, 'e06Qm75//kTEZaIgA31gjuNYl9Me+XLwf3SJLLD3PxM=')
  const ek = Uint8Array.from(atob(kex.k), (c) => c.charCodeAt(0))
  assert.equal(ek.length, 1184)
  assert.equal(hex(await sha256(ek)), 'e68d60857f9cb41f88c278ca430e472c6df5679fd5bac3ce872334293c5d0c42')
  assert.equal(hOffB64, 'Aly6IxnV6oOp38vXFLOTP04cWbNKvzOfgm4ZWG0yxN8=')
  const s = await sharedInput(kex, { x: MAC_X, c: CT }, tOff, tAns)
  assert.equal(hex(s.ssK), 'a1ab161d9f356bb12c11b5f11bd570e019e6fb0c53c7219d935ee6ae06b58500')
  assert.equal(hex(s.ssX), '9e004098efc091d4ec2663b4e9f5cfd4d7064571690b4bea97ab146ab9f35056')
  assert.equal(hex(s.hOff), '025cba2319d5ea83a9dfcbd714b3933f4e1c59b34abf339f826e19586d32c4df')
  assert.equal(hex(s.hAns), '6404bfa6f504d25984bf5ca67ae899fadcd2bb64684de3fb4bdbb44778da7279')
  const k = await deriveBitsHex(s.ikm, s.salt)
  assert.equal(k.pm, '268647750763b5d4cda57e8863f1f47c65cbb94cf20359c98f5f0b8fac0514ee')
  assert.equal(k.mp, '76fde173f7ab8b90c045314b11c9db0e24c3a62f49266cb0771f508e07978cbf')
})

test('프레임: 휴대폰이 봉인한 것과 Mac 프레임 열기가 시험 값과 같다', async () => {
  const { kex, tOff, tAns } = await setup()
  const s = await sharedInput(kex, { x: MAC_X, c: CT }, tOff, tAns)
  const phone = await deriveKeys(s.ikm, s.salt, 'phone')
  const mac = await deriveKeys(s.ikm, s.salt, 'mac')
  const p = new Codec(phone.send, phone.recv)
  const m = new Codec(mac.send, mac.recv)
  const ping = enc.encode('{"t":"ping","ts":1}')
  assert.equal(hex(await p.seal(ping)), 'e100000000000000009e3779feb055a63ac399c8cfa1ee9d3021cca0091296ae3164849a69b9ed3dc0a53211')
  // Mac → 휴대폰 seq0: 'o' 04 "R-01" end=3 "hi\n", seq1: ping
  const out = Uint8Array.of(0x6f, 4, ...enc.encode('R-01'), 0, 0, 0, 0, 0, 0, 0, 3, ...enc.encode('hi\n'))
  const f0 = 'e10000000000000000b14bcc13a2a40764e37c75f420e2449ad52b898ca7aaff9940a92556cdedeac0b8'
  const f1 = 'e100000000000000010e16c999158cfa2c219a2e23c1b7fac56d5af3a4bba0a2351421291a8ddc62c384112a'
  assert.equal(hex(await m.seal(out)), f0)
  assert.equal(hex(await m.seal(ping)), f1)
  // 도착 순서대로 한 번에 넣어도 하나씩 열린다
  const [a, b] = await Promise.all([p.open(unhex(f0)), p.open(unhex(f1))])
  assert.deepEqual(a, out)
  assert.deepEqual(b, ping)
})

test('seq가 어긋나거나 평문·변조 프레임이면 거절한다', async () => {
  const { kex, tOff, tAns } = await setup()
  const s = await sharedInput(kex, { x: MAC_X, c: CT }, tOff, tAns)
  const phone = await deriveKeys(s.ikm, s.salt, 'phone')
  const f1 = unhex('e100000000000000010e16c999158cfa2c219a2e23c1b7fac56d5af3a4bba0a2351421291a8ddc62c384112a')
  await assert.rejects(new Codec(phone.send, phone.recv).open(f1), /seq/)
  await assert.rejects(new Codec(phone.send, phone.recv).open(enc.encode('{"t":"pong"}')), /평문/)
  const f0 = unhex('e10000000000000000b14bcc13a2a40764e37c75f420e2449ad52b898ca7aaff9940a92556cdedeac0b8')
  f0[f0.length - 1] ^= 1
  await assert.rejects(new Codec(phone.send, phone.recv).open(f0), /복호 실패/)
})
