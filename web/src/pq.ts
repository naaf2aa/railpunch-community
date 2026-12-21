// 4.7 양자 내성 연결(rp-pq1). 규약: 설계 문서 v2, 서버 쪽 server/rtc.go.
//
// - 연결마다 버리는 키 두 개(X25519, ML-KEM-768)를 offer에 싣고, Mac이 준 X25519 공개 키·ML-KEM 암호문으로
//   공유값 둘을 만들어 HKDF-SHA256으로 방향별 AES-256-GCM 키를 만든다.
// - 그 뒤 데이터 채널의 모든 메시지는 0xE1 · seq(8B) · 암호문 프레임이다.
// - 이 파일은 화면·i18n과 무관하게 두어 node 시험(scripts/pq.test.ts)에서 그대로 돈다.
import { x25519 } from '@noble/curves/ed25519.js'

const enc = new TextEncoder()
const subtle = () => globalThis.crypto.subtle

export const FRAME = 0xe1
const INFO_PM = 'railpunch-pq1 phone->mac'
const INFO_MP = 'railpunch-pq1 mac->phone'
// 규약 2 ② rp-ping 키: 같은 IKM·salt에서 info만 다르다(server/pq_ping.go)
const INFO_PING_PM = 'railpunch-pq1 ping phone->mac'
const INFO_PING_MP = 'railpunch-pq1 ping mac->phone'
export const PING_FRAME = 0xe2
const SEQ_LIMIT = 2n ** 32n

export const toB64 = (u: Uint8Array) => {
  let s = ''
  for (let i = 0; i < u.length; i += 0x8000) s += String.fromCharCode(...u.subarray(i, i + 0x8000))
  return btoa(s)
}
export const fromB64 = (s: string) => Uint8Array.from(atob(s), (c) => c.charCodeAt(0))
const cat = (...a: Uint8Array[]) => {
  const o = new Uint8Array(a.reduce((n, x) => n + x.length, 0))
  let i = 0
  for (const x of a) { o.set(x, i); i += x.length }
  return o
}
export const sha256 = async (u: Uint8Array) => new Uint8Array(await subtle().digest('SHA-256', u as BufferSource))

// ML-KEM은 크다(약 30KB). 연결할 때만 싣는다.
const mlkem = () => import('@noble/post-quantum/ml-kem.js').then((m) => m.ml_kem768)

/** 휴대폰 쪽 버리는 키. x·k는 offer JSON에 넣는 base64 문자열 그대로다(서명 문장에도 이 문자열을 쓴다). */
export interface Kex { x: string; k: string; xPriv: Uint8Array; dk: Uint8Array }

/** 새 키 두 개. 시험에서만 seed(64B)·xPriv(32B)를 준다. */
export async function newKex(test?: { seed: Uint8Array; xPriv: Uint8Array }): Promise<Kex> {
  const kem = await mlkem()
  const kp = kem.keygen(test?.seed)
  const xPriv = test?.xPriv ?? x25519.utils.randomSecretKey()
  return { x: toB64(x25519.getPublicKey(xPriv)), k: toB64(kp.publicKey), xPriv, dk: kp.secretKey }
}

export const tOffer = (ts: number, x: string, k: string, sdp: string) => `railpunch-offer2\n${ts}\n${x}\n${k}\n${sdp}`
export const tAnswer = (hOfferB64: string, x: string, c: string, sdp: string) => `railpunch-answer2\n${hOfferB64}\n${x}\n${c}\n${sdp}`

/** 공유값 둘(ss_k ‖ ss_x)과 salt(sha256(T_offer) ‖ sha256(T_answer)). 시험이 중간값을 볼 수 있게 따로 둔다. */
export async function sharedInput(kex: Kex, ans: { x: string; c: string }, tOff: string, tAns: string) {
  const kem = await mlkem()
  const ssK = kem.decapsulate(fromB64(ans.c), kex.dk)
  const ssX = x25519.getSharedSecret(kex.xPriv, fromB64(ans.x))
  if (ssX.every((b) => b === 0)) throw new Error('pq: X25519 공유값이 0') // i18n-ok
  const hOff = await sha256(enc.encode(tOff))
  const hAns = await sha256(enc.encode(tAns))
  return { ssK, ssX, hOff, hAns, ikm: cat(ssK, ssX), salt: cat(hOff, hAns) }
}

export type Role = 'phone' | 'mac'

/** 방향별 AES-GCM 키(꺼낼 수 없게). phone은 phone->mac으로 보내고 mac->phone으로 받는다. */
export async function deriveKeys(ikm: Uint8Array, salt: Uint8Array, role: Role, ping = false) {
  const base = await subtle().importKey('raw', ikm as BufferSource, 'HKDF', false, ['deriveKey'])
  const key = (info: string) => subtle().deriveKey({ name: 'HKDF', hash: 'SHA-256', salt: salt as BufferSource, info: enc.encode(info) }, base, { name: 'AES-GCM', length: 256 }, false, ['encrypt', 'decrypt'])
  const [pm, mp] = await Promise.all(ping ? [key(INFO_PING_PM), key(INFO_PING_MP)] : [key(INFO_PM), key(INFO_MP)])
  return role === 'phone' ? { send: pm, recv: mp } : { send: mp, recv: pm }
}

/** 시험용: 키 바이트(hex)를 규약의 시험 값과 맞춰 본다. 실제 연결에서는 쓰지 않는다. */
export async function deriveBitsHex(ikm: Uint8Array, salt: Uint8Array) {
  const base = await subtle().importKey('raw', ikm as BufferSource, 'HKDF', false, ['deriveBits'])
  const bits = async (info: string) => Array.from(new Uint8Array(await subtle().deriveBits({ name: 'HKDF', hash: 'SHA-256', salt: salt as BufferSource, info: enc.encode(info) }, base, 256)), (b) => b.toString(16).padStart(2, '0')).join('')
  return { pm: await bits(INFO_PM), mp: await bits(INFO_MP), pingPM: await bits(INFO_PING_PM), pingMP: await bits(INFO_PING_MP) }
}

/** 휴대폰: answer의 kex로 키를 만든다(answer 서명을 확인한 뒤, setRemoteDescription 전에). */
export async function finishKex(kex: Kex, ans: { x: string; c: string }, tOff: string, tAns: string) {
  const s = await sharedInput(kex, ans, tOff, tAns)
  const [keys, ping] = await Promise.all([deriveKeys(s.ikm, s.salt, 'phone'), deriveKeys(s.ikm, s.salt, 'phone', true)])
  s.ssK.fill(0); s.ssX.fill(0); s.ikm.fill(0); kex.xPriv.fill(0); kex.dk.fill(0)
  const c = new Codec(keys.send, keys.recv)
  c.ping = new PingCodec(ping.send, ping.recv)
  return c
}

function header(seq: bigint) {
  const h = new Uint8Array(9)
  h[0] = FRAME
  new DataView(h.buffer).setBigUint64(1, seq)
  return h
}
const nonceOf = (h: Uint8Array) => { const n = new Uint8Array(12); n.set(h.subarray(1), 4); return n }

/** 한 연결의 프레임 봉인·열기. seq는 부를 때 동기로 매기고, 실제 암호화·복호는 한 줄로 이어서 한다(병렬 금지). */
export class Codec {
  private sendSeq = 0n
  private recvSeq = 0n
  private sendQ: Promise<unknown> = Promise.resolve()
  private recvQ: Promise<unknown> = Promise.resolve()
  private sendKey: CryptoKey
  private recvKey: CryptoKey
  /** 규약 2 rp-ping 암호(같은 키 교환에서 나온 따로 키). finishKex가 채운다 */
  ping?: PingCodec
  constructor(sendKey: CryptoKey, recvKey: CryptoKey) { this.sendKey = sendKey; this.recvKey = recvKey }

  /** 평문 → 프레임. 부른 순서대로 끝난다. */
  seal(pt: Uint8Array): Promise<Uint8Array> {
    const seq = this.sendSeq++
    const run = this.sendQ.then(async () => {
      if (seq >= SEQ_LIMIT) throw new Error('pq: seq 한도') // i18n-ok
      const h = header(seq)
      const ct = new Uint8Array(await subtle().encrypt({ name: 'AES-GCM', iv: nonceOf(h), additionalData: h }, this.sendKey, pt as BufferSource))
      return cat(h, ct)
    })
    this.sendQ = run.catch(() => {})
    return run
  }

  /** 프레임 → 평문. 도착 순서대로 하나씩. 머리·seq가 틀리거나 복호에 실패하면 거절한다(연결을 끊을 것). */
  open(frame: Uint8Array): Promise<Uint8Array> {
    const run = this.recvQ.then(async () => {
      if (frame.length < 9 + 16 || frame[0] !== FRAME) throw new Error('pq: 평문 프레임 거절') // i18n-ok
      const h = frame.slice(0, 9)
      const seq = new DataView(h.buffer, h.byteOffset, 9).getBigUint64(1)
      if (seq !== this.recvSeq) throw new Error(`pq: seq 어긋남(${seq}≠${this.recvSeq})`) // i18n-ok
      let pt: ArrayBuffer
      try {
        pt = await subtle().decrypt({ name: 'AES-GCM', iv: nonceOf(h), additionalData: h }, this.recvKey, frame.subarray(9) as BufferSource)
      } catch {
        throw new Error(`pq: 복호 실패(seq ${seq})`) // i18n-ok
      }
      this.recvSeq++
      return new Uint8Array(pt)
    })
    this.recvQ = run.catch(() => {})
    return run
  }
}

/**
 * 규약 2 ② rp-ping(순서 없음·재전송 없음) 프레임: 0xE2 · seq(8, BE) · AES-256-GCM · tag, nonce 0⁴‖seq, AAD 앞 9바이트(server/pq_ping.go).
 * 받기는 「복호에 성공했고 지금까지 받은 가장 큰 seq보다 큰 것」만. 작거나 같으면 old, 형식·복호 오류는 bad(둘 다 버리기만, 끊지 않음).
 * WebCrypto 복호는 병렬로 끝나는 차례가 바뀌므로 최대 seq는 복호 성공 뒤, 그때의 최대값과 다시 비교해 올린다.
 */
export type PingOpen = { ok: true; pt: Uint8Array } | { ok: false; why: 'old' | 'bad' }

export class PingCodec {
  private sendSeq = 0n
  private recvMax = -1n
  private sendKey: CryptoKey
  private recvKey: CryptoKey
  constructor(sendKey: CryptoKey, recvKey: CryptoKey) { this.sendKey = sendKey; this.recvKey = recvKey }

  /** 평문 → 프레임. seq를 다 쓰면 거절(부른 쪽이 ping1을 끈다) */
  async seal(pt: Uint8Array): Promise<Uint8Array> {
    const seq = this.sendSeq
    if (seq >= SEQ_LIMIT) throw new Error('ping: seq 한도') // i18n-ok
    this.sendSeq++
    return pingSealAt(this.sendKey, seq, pt)
  }

  async open(frame: Uint8Array): Promise<PingOpen> {
    if (frame.length < 9 + 16 || frame[0] !== PING_FRAME) return { ok: false, why: 'bad' }
    const h = frame.slice(0, 9)
    const seq = new DataView(h.buffer).getBigUint64(1)
    if (seq <= this.recvMax) return { ok: false, why: 'old' }
    if (seq >= SEQ_LIMIT) return { ok: false, why: 'bad' }
    let pt: ArrayBuffer
    try {
      pt = await subtle().decrypt({ name: 'AES-GCM', iv: nonceOf(h), additionalData: h }, this.recvKey, frame.subarray(9) as BufferSource)
    } catch {
      return { ok: false, why: 'bad' }
    }
    if (seq <= this.recvMax) return { ok: false, why: 'old' } // 기다리는 사이 같은·더 큰 seq가 먼저 통과함
    this.recvMax = seq
    return { ok: true, pt: new Uint8Array(pt) }
  }
}

/** seq를 정해 봉인(시험 벡터용, PingCodec.seal도 이것을 쓴다) */
export async function pingSealAt(key: CryptoKey, seq: bigint, pt: Uint8Array): Promise<Uint8Array> {
  const h = new Uint8Array(9)
  h[0] = PING_FRAME
  new DataView(h.buffer).setBigUint64(1, seq)
  const ct = new Uint8Array(await subtle().encrypt({ name: 'AES-GCM', iv: nonceOf(h), additionalData: h }, key, pt as BufferSource))
  return cat(h, ct)
}
