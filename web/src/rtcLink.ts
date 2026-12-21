import { getLang, t as tr } from './i18n/core'
import { MACHINE } from './pairRules.ts'
import { deviceFpOk, fpOfDigest } from './pairRules.ts'
import { bundleVersion } from './update'
import { judgePath, type Path } from './linkPath'
import { readPairFail } from './pairFail'
import { pingStale, RetryTimer, rxDead } from './rtcRetry'
import { iceAfterOpenFail, iceFresh, iceKeep, type IceCache } from './iceCache'
import { Codec, finishKex, newKex, tAnswer, tOffer } from './pq'
import { Wire } from './wire.ts'
import { clientField } from './clientInfo.ts'
import { isStandalone } from './addHome.ts'
// 휴대폰 → Mac 직접 연결(WebRTC). 본 화면과 시험 화면(rtc.html)이 같이 쓴다. 서버 쪽은 server/rtc.go.
//
// - 짝 정보(기기 열쇠, Mac 열쇠)는 IndexedDB에. 비밀 열쇠는 꺼낼 수 없게 만든다.
// - 연결: 기기 열쇠로 서명한 offer → Mac이 서명한 answer. 직접 길이 막히면 Cloudflare TURN 중계.
// - 데이터 채널 하나("rp")에 API 요청/응답과 터미널 출력을 같이 싣는다.
// - 끊기면 저절로 다시 붙고, 터미널은 받은 위치부터 이어 받는다.
// - 4.7 양자 내성(rp-pq1, pq.ts): offer에 버리는 키를 싣고, Mac의 v1 answer로 채널 메시지를 모두 AES-GCM 프레임으로 감싼다.
//   v0(키 없는 offer·answer, 평문 채널)는 지웠다(W43, 서버 S32): kex 없는 answer는 받지 않는다.

export interface Paired {
  id: string; macPub: string; macName: string; keys: CryptoKeyPair
  /** 안내 서버 Mac별 길(S36): Mac id와, 그 Mac이 Mac별 길로 붙어 있는지. 없으면 옛 길(W47) */
  macId?: string
  perMac?: boolean
  /** 옛 판이 저장한 표시(v0을 지운 뒤로는 읽지 않는다, W43) */
  macPQ?: boolean
}

function idb<T>(mode: IDBTransactionMode, fn: (s: IDBObjectStore) => IDBRequest<T>): Promise<T> {
  return new Promise((ok, bad) => {
    const open = indexedDB.open('railpunch-rtc', 1)
    open.onupgradeneeded = () => open.result.createObjectStore('kv')
    open.onerror = () => bad(open.error)
    open.onsuccess = () => {
      const req = fn(open.result.transaction('kv', mode).objectStore('kv'))
      req.onsuccess = () => ok(req.result)
      req.onerror = () => bad(req.error)
    }
  })
}
export const loadPaired = () => idb<Paired | undefined>('readonly', (s) => s.get('device')).catch(() => undefined)
export const savePaired = (p: Paired) => idb('readwrite', (s) => s.put(p, 'device'))
/** 새로 짝을 맺었다는 표시(이지 「처음 묻기」, App이 첫 연결에서 읽고 지운다). 짝 맺기 뒤에는 늘 새로 고침·새 주소로 열리므로 저장소로 넘긴다. 사생활 모드면 못 써서 묻지 않음 */
export const JUST_PAIRED = 'rp.justPaired'
export const markJustPaired = () => { try { localStorage.setItem(JUST_PAIRED, '1') } catch { /* 사생활 모드 */ } }
/** 이 기기의 짝 정보와 푸시 열쇠를 함께 지운다. 사용자 동작(짝 끊기·다시 짝 맺기)에서만 부른다. */
export const dropPaired = async () => {
  await idb('readwrite', (s) => s.delete('device'))
  await idb('readwrite', (s) => s.delete(PUSHKEYS)).catch(() => {})
}

// 4.7 ② 푸시 열쇠(설계 문서 확정). v1 채널로 온 {"t":"pushkey","k","id"}를
// 꺼낼 수 없는 AES-GCM CryptoKey로 바꿔 'pushkey:<kid>'에 둔다. 서비스 워커(public/sw.js)가 같은 DB에서 읽어 알림을 푼다.
const PUSHKEYS = IDBKeyRange.bound('pushkey:', 'pushkey:\uffff')
export async function savePushKey(kid: unknown, k: unknown) {
  if (typeof kid !== 'number' || !Number.isSafeInteger(kid) || typeof k !== 'string') return
  const raw = unb64(k)
  try {
    if (raw.length !== 32) return
    const key = await crypto.subtle.importKey('raw', raw, 'AES-GCM', false, ['decrypt'])
    await idb('readwrite', (s) => s.put({ kid, key }, `pushkey:${kid}`))
  } finally {
    raw.fill(0)
  }
}

/** 서버 오류 응답을 화면 문구로. 예전 서버는 문장, S12부터는 JSON {error, reason}(409 등)도 준다.
 *  reason(typing|waiting 등)은 오류의 reason 속성으로 남긴다. */
export class ApiError extends Error {
  status: number
  reason?: string
  /** 오류 본문 JSON 전체(503 reconnecting의 retryIn·400 offline의 edgeCode 등, 1.0.5) */
  data?: Record<string, unknown>
  constructor(msg: string, status: number, reason?: string, data?: Record<string, unknown>) { super(msg); this.status = status; this.reason = reason; this.data = data }
}
export function apiError(status: number, body: unknown, fallback: string): ApiError {
  let v = body
  if (typeof v === 'string') { const s = v.trim(); if (s.startsWith('{')) { try { v = JSON.parse(s) } catch { /* 문장 그대로 */ } } }
  if (v && typeof v === 'object' && typeof (v as { error?: unknown }).error === 'string') {
    // reason(옛 이름)이나 code(라이선스 등, W52)를 까닭으로 둔다
    const o = v as { error: string; reason?: unknown; code?: unknown }
    const why = typeof o.reason === 'string' && o.reason ? o.reason : typeof o.code === 'string' && o.code ? o.code : undefined
    return new ApiError(o.error, status, why, v as Record<string, unknown>)
  }
  return new ApiError(typeof v === 'string' && v.trim() ? v.trim() : fallback, status)
}

export const b64 = (buf: ArrayBuffer) => btoa(String.fromCharCode(...new Uint8Array(buf)))
export const unb64 = (s: string) => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/') + '='.repeat((4 - (s.length % 4)) % 4)), (c) => c.charCodeAt(0))
const enc = new TextEncoder()
export const ECDSA = { name: 'ECDSA', namedCurve: 'P-256' } as const
const SIGN = { name: 'ECDSA', hash: 'SHA-256' } as const

export async function sign(keys: CryptoKeyPair, msg: string) {
  return b64(await crypto.subtle.sign(SIGN, keys.privateKey, enc.encode(msg)))
}
export async function verify(pubB64: string, msg: string, sig: string) {
  const pub = await crypto.subtle.importKey('spki', unb64(pubB64), ECDSA, false, ['verify'])
  return crypto.subtle.verify(SIGN, pub, unb64(sig), enc.encode(msg))
}

/** SHA-256 해시(base64). answer 서명이 내가 보낸 offer에 묶였는지 확인할 때 쓴다. */
export async function sha256b64(text: string) {
  return b64(await crypto.subtle.digest('SHA-256', enc.encode(text)))
}

// ---------- 안내 서버 길(W47, S36 1단계) ----------
/** base32 소문자·채움 없음(RFC 4648). Mac id = base32(SHA-256(SPKI) 앞 16바이트) = QR 속 열쇠 지문과 같은 바이트 */
export function base32(bytes: Uint8Array): string {
  const A = 'abcdefghijklmnopqrstuvwxyz234567'
  let out = '', bits = 0, v = 0
  for (const b of bytes) {
    v = (v << 8) | b; bits += 8
    while (bits >= 5) { out += A[(v >>> (bits - 5)) & 31]; bits -= 5 }
  }
  if (bits > 0) out += A[(v << (5 - bits)) & 31]
  return out
}
const MAC_ID = /^[a-z2-7]{26}$/
/** 안내 서버로 가는 경로. Mac이 Mac별 길로 붙어 있다고 알 때만 ?mac=<id>를 붙인다.
 *  모르면 옛 길(Mac이 옛 길로 붙어 있는데 붙이면 빈 칸으로 가서 503) */
export const edgePath = (path: string, p?: { macId?: string; perMac?: boolean } | null) =>
  p?.perMac && p.macId && MAC_ID.test(p.macId) ? `${path}?mac=${p.macId}` : path

/** 짝 QR에 넣을 주소(base). 휴대폰이 닿는 https 공개 주소일 때만 보낸다.
 *  Mac 안(127.0.0.1·localhost, 배포판 전용 창·개발판)이면 비워서 서버가 아는 공개 주소(기본 railpun.ch)를 쓰게 한다 */
export function pairBase(): string {
  if (location.protocol !== 'https:') return ''
  if (/^(localhost|127\.|\[::1\]$)/.test(location.hostname)) return ''
  return location.origin
}

export const deviceName = () =>
  /iPhone/.test(navigator.userAgent) ? 'iPhone' : /iPad/.test(navigator.userAgent) ? 'iPad' : /Android/.test(navigator.userAgent) ? 'Android' : tr('rtcLink.browser')

/** Mac 화면의 6자리 번호(또는 QR 속 번호)로 짝을 맺는다. 돌려주는 지문을 Mac 화면의 지문과 맞춰 보게 한다. */
/** 기기 지문(짝 정리 1.2.0): 공개 열쇠 SPKI DER의 sha256 앞 4바이트 「ABCD-EF01」. 서버 fp·deviceFp와 같은 꼴(iOS 검토와 같은 원칙) */
export async function spkiFp(spki: ArrayBuffer): Promise<string> {
  return fpOfDigest(new Uint8Array(await crypto.subtle.digest('SHA-256', spki)))
}
/** 서버가 돌려준 deviceFp가 있으면 직접 계산한 값과 같아야 한다(다르면 가운데서 열쇠가 바뀐 것: 멈춘다). 옛 서버(없음)는 계산값 그대로 */
export function checkDeviceFp(mine: string, server: unknown): void {
  if (!deviceFpOk(mine, server)) throw new Error(tr('rtcLink.deviceFpMismatch'))
}

export async function pairWithCode(code: string, via?: { macId?: string; perMac?: boolean }): Promise<{ paired: Paired; fingerprint: string; deviceFp: string }> {
  const keys = await crypto.subtle.generateKey(ECDSA, false, ['sign', 'verify'])
  const spki = await crypto.subtle.exportKey('spki', keys.publicKey)
  const pub = b64(spki)
  const deviceFp = await spkiFp(spki)
  // kind: 조작권 이름(서버 S10). railpun.ch를 거치면 UA가 없어 서버가 이것으로 가린다
  const r = await fetch(edgePath('/api/rtc/pair', via), { method: 'POST', credentials: 'include', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ code, pub, name: deviceName(), kind: 'web', ...clientField(navigator.userAgent, navigator.maxTouchPoints, isStandalone()) }) })
  if (!r.ok) {
    // edge·Mac 서버는 {code, error}: 번호 없음·만료(404), 그 Mac이 안 붙음(503), 너무 많이 틀림(429)은 화면 언어로
    const f = readPairFail(await r.text())
    throw new Error(f.key ? tr(`rtcLink.${f.key}`, { machine: MACHINE }) : f.msg || tr('rtcLink.pairingFailed', { status: r.status }))
  }
  const out = await r.json() as { device: string; macPub: string; name?: string; macId?: string; perMac?: boolean; deviceFp?: string }
  checkDeviceFp(deviceFp, out.deviceFp)
  const fp = new Uint8Array(await crypto.subtle.digest('SHA-256', unb64(out.macPub)))
  const hex = (a: Uint8Array) => Array.from(a, (v) => v.toString(16).padStart(2, '0')).join('').toUpperCase()
  // Mac별 길 여부는 서버가 짝 응답에 perMac:true로 알려 줄 때만(없으면 옛 길). Mac id는 열쇠로 직접 계산해 서버 값과 맞춘다
  const macId = base32(fp.slice(0, 16))
  const paired: Paired = { id: out.device, macPub: out.macPub, macName: out.name || 'Mac', keys, macId, perMac: out.perMac === true || (via?.perMac === true && out.perMac !== false) }
  await savePaired(paired)
  markJustPaired()
  return { paired, fingerprint: `${hex(fp.slice(0, 2))}-${hex(fp.slice(2, 4))}`, deviceFp }
}

// ---------- 신호(offer → answer) ----------
/** 연결 실패. stop이면 다시 해 봐도 소용없는 경우(짝 끊김, 서명 틀림, 양자 내성 필요)라 저절로 다시 붙지 않는다. */
export class LinkError extends Error {
  code?: string
  stop: boolean
  constructor(msg: string, code: string | undefined, stop: boolean) { super(msg); this.code = code; this.stop = stop }
}

/** offer를 보내고 Mac의 answer를 확인한다. v1이면 채널을 감쌀 Codec을 함께 돌려준다(setRemoteDescription 전에 키가 준비된다).
 *  본 화면과 시험 화면(rtc.ts)이 같이 쓴다: 같은 기기 열쇠를 쓰는 화면은 모두 v1이어야 한다(규약 v2 3번). */
export async function signal(paired: Paired, sdp: string): Promise<{ sdp: string; codec: Codec; macMs: number }> {
  const kex = await newKex()
  const ts = Date.now()
  const tOff = tOffer(ts, kex.x, kex.k, sdp)
  const body = {
    device: paired.id, sdp, ts, kind: 'web', // kind는 조작권 이름표일 뿐이라 서명에 넣지 않는다(서버 S10)
    build: bundleVersion(), // 실린 번들 해시 앞 8자, 서버가 로그에 찍는다(S17·W25). 서명에 넣지 않는다
    kex: { v: 1, x: kex.x, k: kex.k },
    sig2: await sign(paired.keys, tOff),
  }
  const tm = performance.now()
  const r = await fetch(edgePath('/api/rtc/offer', paired), { method: 'POST', credentials: 'include', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })
  if (!r.ok) {
    const text = (await r.text()).trim()
    let code: string | undefined
    let msg = text
    try { const j = JSON.parse(text) as { code?: string; error?: string }; code = j.code; msg = j.error ?? text } catch { /* 옛 서버는 문장으로 답한다 */ }
    // 옛 서버는 code 없이 한국어 문장으로 답한다
    if (code === 'unpaired' || (!code && r.status === 403 && /짝 맺은 기기가 아닙니다/.test(text))) { // i18n-ok
      // 거절 응답에는 Mac 서명이 없다(신호 길에서 꾸밀 수 있다). 그래서 여기서는 아무것도 지우지 않고 멈추기만 한다.
      // 짝 정보는 사용자가 「다시 짝 맺기」를 누를 때 지운다(PairScreen forgotten, 설계 문서 (a)).
      throw new LinkError(tr('rtcLink.macDoesntKnow', { mac: paired.macName }), 'unpaired', true)
    }
    if (code === 'pq-required') throw new LinkError(tr('rtcLink.pqRequired', { mac: paired.macName }), code, true)
    // 체험이 끝나 휴대폰 연결이 막힘(402 license, W52). 구매 안내는 하지 않고 Mac에서 확인하라고만. 저절로 다시 붙지 않는다
    if (code === 'license' || r.status === 402) throw new LinkError(tr('license.blockedPhone'), 'license', true)
    throw new LinkError(tr('rtcLink.signalingServer', { msg }), code, false)
  }
  const macMs = Math.round(performance.now() - tm)
  const ans = await r.json() as { sdp: string; kex?: { v: number; x: string; c: string }; sig2?: string }
  const badSig = () => new LinkError(tr('rtcLink.theMacsSignatureDoesnt', { mac: paired.macName }), 'bad-sig', true)
  // kex 없는 answer(옛 v0)는 받지 않는다. 중간에서 연결을 낮추려는 것일 수도 있다(W43)
  if (!ans.kex || !ans.sig2) throw new LinkError(tr('rtcLink.pqDowngrade', { mac: paired.macName }), 'pq-required', true)
  if (ans.kex.v !== 1) throw badSig()
  const tAns = tAnswer(await sha256b64(tOff), ans.kex.x, ans.kex.c, ans.sdp)
  if (!(await verify(paired.macPub, tAns, ans.sig2))) throw badSig()
  return { sdp: ans.sdp, codec: await finishKex(kex, ans.kex, tOff, tAns), macMs }
}

export { Wire } from './wire.ts' // 규약 2: node 시험을 위해 따로 뒀다(scripts/wire.test.ts)

// ---------- 연결 ----------
export type { Path }
export interface LinkState { status: 'off' | 'connecting' | 'open' | 'retrying'; path?: Path; rtt?: number; reconnectMs?: number; bytes: number; note?: string; /** 양자 내성(rp-pq1)으로 감싼 연결 */ pq?: boolean }
type Sub = { off: number; data: (b: Uint8Array) => void; exit: () => void; reset?: () => void; ctl?: (owner: string, you: boolean) => void; link?: (state: 'online' | 'offline') => void }

const STUN: RTCIceServer[] = [{ urls: ['stun:stun.cloudflare.com:3478', 'stun:stun.l.google.com:19302'] }]

export class RtcLink {
  paired: Paired | null = null
  /** 연결 문구에 쓰는 서버(Mac) 이름. 짝 맺을 때 받은 이름, 없으면 'Mac' */
  get mac() { return this.paired?.macName || 'Mac' }
  state: LinkState = { status: 'off', bytes: 0 }
  private pc: RTCPeerConnection | null = null
  private dc: RTCDataChannel | null = null
  private wire: Wire | null = null
  private reqId = 0
  private pending = new Map<number, (v: { status: number; body: unknown }) => void>()
  private subs = new Map<string, Sub>()
  private listeners = new Set<(s: LinkState) => void>()
  private openWaiters: (() => void)[] = []
  private failWaiters: ((e: Error) => void)[] = []
  /** 마지막 연결 실패의 거절 code(unpaired 등). 화면이 무엇을 보여 줄지 고를 때 쓴다 */
  lastCode?: string
  private connecting = false
  private want = false
  private retry = 0
  /** 다시 잇기 타이머: 성공·stop·새 connect 때 지우고, 터질 때 이미 열려 있으면 그냥 끝난다(rtcRetry.ts) */
  private retryTimer = new RetryTimer(() => this.isOpen)
  private lostTimer = 0
  /** 마지막으로 인증된 Mac 프레임(텍스트·바이너리, pong 포함)을 받은 때. 무응답 판단은 이것으로 한다(rxDead) */
  private lastRx = 0
  /** 지난 확인(tick) 때 선택된 candidate-pair의 bytesReceived. 늘었으면 큰 메시지가 오는 중이다(rxDead grew) */
  private rxBytes: number | undefined
  // 규약 2(설계 문서): caps 답에 ping1이 있고 rp-ping이 열렸을 때만 ping을 rp-ping으로 보낸다
  private pingDC: RTCDataChannel | null = null
  private ping1 = false
  /** caps 답에 ping1이 있었나. rp-ping이 그 뒤에 열려도 켤 수 있게 따로 둔다 */
  private capsPing = false
  /** ping1을 켠 때·rp-ping pong을 마지막으로 받은 때(복호 성공 뒤, 도착 시각). pong이 4초 없으면 rp ping으로 돌아간다 */
  private pingSince = 0
  private lastPong = 0
  private pingBad = 0
  /** TURN 자격: 응답 ttl − 10분까지 보관(iceCache.ts) */
  private ice: IceCache<RTCIceServer[]> | null = null
  private timer = 0
  log: (text: string) => void = () => {}

  onState(fn: (s: LinkState) => void) {
    this.listeners.add(fn)
    fn(this.state)
    return () => { this.listeners.delete(fn) }
  }
  private set(p: Partial<LinkState>) {
    this.state = { ...this.state, ...p }
    for (const fn of this.listeners) fn(this.state)
  }
  get isOpen() { return this.dc?.readyState === 'open' && this.state.status === 'open' }

  /** 연결을 시작하고 처음 열릴 때까지 기다린다(그 뒤로는 끊겨도 저절로 다시 붙는다). */
  start(paired: Paired, timeoutMs = 20000): Promise<void> {
    this.paired = paired
    if (!this.want) {
      this.want = true
      document.addEventListener('visibilitychange', () => {
        if (document.visibilityState === 'visible' && this.want && !this.isOpen) void this.connect(tr('rtcLink.screenReturned'))
      })
      window.addEventListener('online', () => { if (this.want && !this.isOpen) void this.connect(tr('rtcLink.networkReturned')) })
      this.timer = window.setInterval(() => void this.tick(), 2000)
      void this.connect(tr('rtcLink.firstConnection'))
    }
    return this.waitOpen(timeoutMs)
  }
  stop() {
    this.want = false
    clearInterval(this.timer)
    this.retryTimer.clear()
    this.pc?.close()
    this.pc = null
    this.dc = null
    this.pingDC = null
    this.ping1 = false
    this.set({ status: 'off' })
  }
  /** 일부러 끊었다 다시 붙기(시험용) */
  drop() {
    this.pc?.close()
    this.dc = null
    this.lost(tr('rtcLink.disconnectedOnPurpose'))
  }

  private waitOpen(ms: number) {
    if (this.isOpen) return Promise.resolve()
    return new Promise<void>((ok, bad) => {
      const forget = () => { this.openWaiters = this.openWaiters.filter((f) => f !== done); this.failWaiters = this.failWaiters.filter((f) => f !== fail) }
      const t = setTimeout(() => { forget(); bad(new Error(tr('rtcLink.couldntConnectToThe', { mac: this.mac }))) }, ms)
      const done = () => { clearTimeout(t); forget(); ok() }
      // 다시 붙지 않을 실패(unpaired·서명 틀림·pq-required)면 시간 끝까지 기다리지 않고 바로 알린다
      const fail = (e: Error) => { clearTimeout(t); forget(); bad(e) }
      this.openWaiters.push(done)
      this.failWaiters.push(fail)
    })
  }

  private send(v: object) {
    if (this.wire && this.wire.dc === this.dc) this.wire.send(v)
  }

  /** 1.3.0 본인 확인(관문) 프레임 {t:"gate",…}: E2E 채널 안에서만 오간다(gate/gate.ts) */
  private gateFns = new Set<(m: Record<string, unknown>) => void>()
  onGate(fn: (m: Record<string, unknown>) => void) { this.gateFns.add(fn); return () => { this.gateFns.delete(fn) } }
  sendGate(v: Record<string, unknown>): boolean {
    if (!this.isOpen || !this.wire || this.wire.dc !== this.dc) return false
    this.send({ ...v, t: 'gate' })
    return true
  }

  /** 기존 HTTP API를 채널로 부른다. 끊겨 있으면 다시 붙을 때까지 잠깐 기다린다. */
  async request<T>(method: string, path: string, body?: unknown): Promise<T> {
    if (!this.isOpen) await this.waitOpen(15000)
    const r = await new Promise<{ status: number; body: unknown }>((ok, bad) => {
      const id = ++this.reqId
      this.pending.set(id, ok)
      this.send({ t: 'req', id, method, path, body, lang: getLang() })
      setTimeout(() => { if (this.pending.delete(id)) bad(new Error(tr('rtcLink.noResponseFromThe', { mac: this.mac }))) }, 15000)
    })
    // 규약 2: 휴대폰이 모을 수 없는 크기(32MB 넘음)면 서버가 413 too-large. 서버 문구는 한국어뿐이라 화면 문구로 바꾼다
    if (r.status === 413 && (r.body as { code?: unknown } | null)?.code === 'too-large') throw apiError(413, { error: tr('rtcLink.tooLarge'), code: 'too-large' }, '')
    if (r.status >= 400) throw apiError(r.status, r.body, tr('rtcLink.serverResponded', { status: r.status }))
    return r.body as T
  }

  /** 세션 터미널 출력 받기. 다시 붙으면 받은 위치부터 이어 받는다. */
  subscribe(id: string, data: (b: Uint8Array) => void, exit: () => void, reset?: () => void, ctl?: (owner: string, you: boolean) => void, link?: (state: 'online' | 'offline') => void) {
    this.subs.set(id, { off: 0, data, exit, reset, ctl, link })
    this.send({ t: 'sub', s: id, off: 0 })
    return {
      input: (d: string) => this.send({ t: 'in', s: id, d }),
      /** force: 크기가 같아도 다시 그리게(처음 붙을 때만 쓴다) */
      resize: (c: number, r: number, force = false) => this.send({ t: 'resize', s: id, c, r, f: force }),
      /** 여기에서 조작하기: 조작권과 크기를 가져온다(server/control.go) */
      take: (c: number, r: number) => this.send({ t: 'take', s: id, c, r }),
      close: () => { this.subs.delete(id); this.send({ t: 'unsub', s: id }) },
    }
  }

  private async iceServers(p: Paired): Promise<RTCIceServer[]> {
    if (iceFresh(this.ice, Date.now())) return this.ice.servers
    try {
      const ts = Date.now()
      const r = await fetch(edgePath('/api/rtc/ice', p), { method: 'POST', credentials: 'include', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ device: p.id, ts, sig: await sign(p.keys, `railpunch-ice\n${ts}`) }) })
      if (!r.ok) throw new Error(String(r.status))
      const j = await r.json() as { iceServers: RTCIceServer[]; ttl?: number }
      const servers = j.iceServers
      this.ice = iceKeep(servers, Date.now(), j.ttl)
      if (servers.some((s) => s.username)) this.log(tr('rtcLink.gotRelayServerCredentials'))
      return servers
    } catch (e) {
      this.log(tr('rtcLink.couldntGetRelayServer', { message: (e as Error).message }))
      return STUN
    }
  }

  private async connect(reason: string) {
    const paired = this.paired
    if (!paired || this.connecting) return
    this.connecting = true
    this.retryTimer.clear() // 화면 돌아옴·네트워크 돌아옴 등 다른 까닭으로 먼저 붙기 시작하면 걸어 둔 것은 지운다
    const t0 = performance.now()
    this.set({ status: this.state.status === 'off' ? 'connecting' : 'retrying', path: undefined })
    let opening = false // 채널이 열리기를 기다리던 중 실패면 TURN 자격이 낡았을 수 있다
    try {
      this.pc?.close()
      const servers = await this.iceServers(paired)
      const p = new RTCPeerConnection({ iceServers: servers })
      this.pc = p
      const ch = p.createDataChannel('rp', { ordered: true })
      ch.binaryType = 'arraybuffer'
      this.dc = ch
      // 규약 2 rp-ping: 같은 SCTP라 SDP는 그대로. 옛 서버도 채널은 열리므로(DCEP ACK) 「열림 = 새 서버」로 보지 않는다
      const pch = p.createDataChannel('rp-ping', { ordered: false, maxRetransmits: 0 })
      pch.binaryType = 'arraybuffer' // Safari 기본은 blob
      this.pingDC = pch
      this.ping1 = false; this.capsPing = false; this.pingSince = 0; this.lastPong = 0; this.pingBad = 0
      pch.onopen = () => { if (this.pingDC === pch) this.pingOn() }
      pch.onmessage = (e) => { if (this.pingDC === pch) this.onPing(e, performance.now()) }
      pch.onclose = () => { if (this.pingDC === pch) this.pingOff('closed') } // 이 채널만 닫히면 연결은 그대로
      const opened = new Promise<void>((ok, bad) => {
        ch.onopen = () => ok()
        setTimeout(() => bad(new Error(tr('rtcLink.didntOpenWithin15'))), 15000)
      })
      ch.onmessage = (e) => { if (this.wire?.dc === ch) this.wire.receive(e) }
      ch.onclose = () => { if (this.dc === ch) this.lost(tr('rtcLink.channelClosed')) }
      p.onconnectionstatechange = () => {
        if (this.pc !== p) return
        if (p.connectionState === 'failed' || p.connectionState === 'disconnected') this.lost(tr('rtcLink.connection', { connectionState: p.connectionState }))
      }
      await p.setLocalDescription(await p.createOffer())
      // 후보를 다 모을 때까지 기다리지 않는다. 중계 후보가 하나 나오면(없으면 인터넷 주소 후보) 0.15초 뒤 보낸다.
      const tg = performance.now()
      await new Promise<void>((ok) => {
        if (p.iceGatheringState === 'complete') return ok()
        const hasTurn = servers.some((x) => x.username)
        let soon = 0
        p.onicegatheringstatechange = () => p.iceGatheringState === 'complete' && ok()
        p.onicecandidate = (e) => {
          const t = e.candidate?.type
          if (!soon && (t === 'relay' || (!hasTurn && t === 'srflx'))) soon = window.setTimeout(ok, 150)
        }
        setTimeout(ok, hasTurn ? 2500 : 1500)
      })
      const gatherMs = Math.round(performance.now() - tg)
      const sdp = p.localDescription!.sdp
      let ans: Awaited<ReturnType<typeof signal>>
      try {
        ans = await signal(paired, sdp)
      } catch (e) {
        if ((e as LinkError).code === 'unpaired') this.want = false // 다시 붙지 않는다. 화면이 「다시 짝 맺기」를 보여 준다
        throw e
      }
      const { macMs, codec } = ans
      // 키는 setRemoteDescription 전에 준비한다: 채널이 열리자마자 오는 Mac 프레임을 놓치지 않게
      this.wire?.close()
      this.wire = new Wire(ch, codec, {
        text: (m, size) => this.onText(m, size),
        bin: (b) => this.onBinary(b),
        fail: (why) => { if (this.dc === ch) { this.log(why); this.lost(why) } },
        rx: () => { if (this.dc === ch) this.lastRx = performance.now() },
      })
      this.set({ pq: true })
      await p.setRemoteDescription({ type: 'answer', sdp: ans.sdp })
      opening = true
      await opened
      this.lastRx = performance.now()
      this.rxBytes = undefined // 새 연결의 pair는 처음부터 다시 센다
      const ms = Math.round(performance.now() - t0)
      this.log(tr('rtcLink.openedInMsGathering', { reason, ms, gatherMs, macMs, mac: this.mac }))
      this.log(tr('rtcLink.pqOn'))
      this.retry = 0
      this.retryTimer.clear()
      // 규약 2: caps를 sub·req보다 먼저(Wire.send는 부른 차례로 seq를 매긴다). 답이 없으면(옛 서버) 규약 1 그대로, 기다리지 않는다
      // 「열림」을 알리기 전에 보낸다: 상태 알림을 받은 화면이 그 자리에서 req를 보낼 수 있다
      this.send({ t: 'caps', v: ['frag1', 'ping1'] })
      this.set({ status: 'open', reconnectMs: ms, note: undefined })
      for (const [id, s] of this.subs) this.send({ t: 'sub', s: id, off: s.off }) // 빠진 출력만 이어 받기
      this.lastCode = undefined
      for (const f of this.openWaiters.slice()) f()
      void this.tick()
    } catch (e) {
      const msg = (e as Error).message
      this.log(tr('rtcLink.connectionFailed', { msg }))
      this.lastCode = (e as LinkError).code
      // 채널을 못 열었으면 받은 지 10분 넘은 TURN 자격은 버려 다음 시도에서 새로 받는다(실패마다 받지 않음: 하루 한도 48)
      if (opening) this.ice = iceAfterOpenFail(this.ice, Date.now())
      if ((e as LinkError).stop) for (const f of this.failWaiters.slice()) f(e as Error)
      // Mac이 잠깐 꺼졌거나 네트워크가 바뀌는 중일 수 있다. 화면이 보이는 동안 1→2→4→8→15초 간격으로 다시 해 본다.
      if (this.want && this.paired && document.visibilityState === 'visible' && !(e as LinkError).stop) {
        const wait = Math.min(15000, 1000 * 2 ** this.retry++)
        this.set({ status: 'retrying', note: msg })
        this.retryTimer.arm(wait, () => void this.connect(tr('rtcLink.tryAgain')))
      } else this.set({ status: 'off', note: msg })
    } finally {
      this.connecting = false
    }
  }

  private lost(why: string) {
    if (!this.want) return
    this.set({ status: 'retrying' })
    this.log(why)
    clearTimeout(this.lostTimer)
    // 연결이 죽어도 데이터 채널은 한동안 "열림"으로 남는다. 채널 상태가 아니라 이 신호를 믿고 새로 붙는다.
    const dead = this.pc
    this.dc = null
    this.pingDC = null
    this.ping1 = false
    this.lostTimer = window.setTimeout(() => {
      if (document.visibilityState !== 'visible') return
      if (this.pc === dead) dead?.close()
      void this.connect(tr('rtcLink.reconnect'))
    }, 300)
  }

  private onText(m: Record<string, any>, size: number) { // eslint-disable-line @typescript-eslint/no-explicit-any
    {
      this.state.bytes += size // lastRx는 Wire rx(조각 하나마다)에서 올린다
      if (m.t === 'res') { this.pending.get(m.id)?.({ status: m.status, body: m.body }); this.pending.delete(m.id) }
      else if (m.t === 'pong') { if (!this.ping1) this.set({ rtt: Math.round(performance.now() - m.ts) }) }
      else if (m.t === 'caps') this.onCaps(m.v)
      // tick(규약 2, ping1일 때 rp가 10초 조용하면 서버가 보냄)은 rx로 살아 있음만 올리고 버린다
      else if (m.t === 'exit') this.subs.get(m.s)?.exit()
      else if (m.t === 'ctl') this.subs.get(m.s)?.ctl?.(m.owner, m.you)
      else if (m.t === 'gate') for (const fn of this.gateFns) fn(m)
      // ⑦ 휴대폰 → 주인 → 일꾼 다리: 일꾼이 끊기면 offline, 다시 붙으면 online(주인이 sub를 다시 건다)
      else if (m.t === 'link' && (m.state === 'online' || m.state === 'offline')) this.subs.get(m.s)?.link?.(m.state)
      else if (m.t === 'pushkey') {
        // 암호 채널로만 온다. 저장한 뒤 이 브라우저의 푸시 구독을 채널로 다시 올려 서버가 기기에 잇게 한다(W26)
        void savePushKey(m.id, m.k).then(() => import('./push')).then((p) => p.relinkPush(m.id).catch((e) => p.relinkFailed(e)))
          .catch((e) => this.log(String((e as Error)?.message ?? e))) // 열쇠 저장 실패도 기록에(W30 ③)
      }
    }
  }

  /** 규약 2 caps 답: 서버가 아는 것만 온다. ping1은 rp-ping이 열려 있을 때만 켠다 */
  private onCaps(v: unknown) {
    const got = Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string').slice(0, 16) : []
    this.log(`caps v=${got.join(',') || '-'}`) // i18n-ok
    this.capsPing = got.includes('ping1')
    this.pingOn()
  }

  /** caps 답에 ping1이 있었고 rp-ping이 열려 있으면 켠다(둘 중 늦게 온 쪽에서 부른다) */
  private pingOn() {
    if (this.ping1 || !this.capsPing || this.pingDC?.readyState !== 'open' || !this.wire?.codec.ping) return
    this.ping1 = true
    this.pingSince = performance.now()
    this.pingBad = 0
    this.log('ping-ch on') // i18n-ok
  }

  /** rp-ping 프레임: 도착 시각(at)은 onmessage에서 찍고 복호 성공 뒤에만 쓴다. old·bad는 버리기만, bad 3번이면 ping1을 끈다 */
  private onPing(e: MessageEvent, at: number) {
    const pc = this.wire?.codec.ping
    if (!this.ping1 || !pc || !(e.data instanceof ArrayBuffer)) return
    const dc = this.pingDC
    void pc.open(new Uint8Array(e.data)).then((r) => {
      if (this.pingDC !== dc || !this.ping1) return
      if (!r.ok) { if (r.why === 'bad' && ++this.pingBad >= 3) this.pingOff('decrypt3'); return }
      let m: { t?: unknown; ts?: unknown }
      try { m = JSON.parse(new TextDecoder().decode(r.pt)) } catch { return }
      if (m.t !== 'pong' || typeof m.ts !== 'number') return
      this.lastPong = Math.max(this.lastPong, at)
      this.set({ rtt: Math.round(at - m.ts) }) // 줄 선 rp 자료에 부풀지 않는 rtt
    })
  }

  private pingOff(why: string) {
    this.capsPing = false // 이 연결에서는 다시 켜지 않는다(다시 붙으면 caps부터)
    if (!this.ping1) return
    this.ping1 = false
    this.log(`ping-ch off ${why}`) // i18n-ok
  }

  /** ping 보내기: ping1이고 rp-ping이 열려 있으면 그쪽(따로 키), 아니면 rp */
  private sendPing() {
    const v = { t: 'ping', ts: performance.now() }
    const dc = this.pingDC, pc = this.wire?.codec.ping
    if (!this.ping1 || !dc || dc.readyState !== 'open' || !pc) return this.send(v)
    pc.seal(new TextEncoder().encode(JSON.stringify(v))).then(
      (f) => { if (this.pingDC === dc && dc.readyState === 'open') dc.send(f as Uint8Array<ArrayBuffer>) },
      () => { this.pingOff('seq'); this.send(v) },
    )
  }

  private onBinary(buf: Uint8Array) {
    this.state.bytes += buf.length
    if (buf[0] !== 0x6f) return
    const n = buf[1]
    const id = new TextDecoder().decode(buf.subarray(2, 2 + n))
    const end = Number(new DataView(buf.buffer, buf.byteOffset + 2 + n, 8).getBigUint64(0))
    const s = this.subs.get(id)
    if (!s) return
    const chunk = buf.subarray(10 + n)
    // Mac 서버를 다시 켜면 위치를 처음부터 다시 센다. 받은 조각의 시작이 내가 아는 위치보다 앞이면 처음부터 다시 오는 것이니 화면을 비운다.
    if (end - chunk.length < s.off) s.reset?.()
    s.off = end
    s.data(chunk)
  }

  private async tick() {
    // 확인 신호: 2초마다 묻고 5초 넘게 답이 없으면 끊긴 것으로 본다(Mac이 꺼졌거나 네트워크가 바뀜)
    // 셀룰러에서 큰 자료 뒤에 pong이 줄 서도 끊지 않게, pong만이 아니라 마지막 받음으로 본다(12/10 검토 기기 로그)
    // 받는 중인 큰 메시지는 onmessage 전이라 lastRx가 안 바뀐다. 그래서 판단 앞에 전송 계층 바이트(선택된 pair)를 본다
    const pc = this.pc
    // getStats가 실패해도 끊김 판단은 건너뛰지 않는다(stats 없음 = grew 아님, 예전처럼 5초)
    const st = pc && pc.connectionState === 'connected' ? await pc.getStats().catch(() => undefined) : undefined
    if (pc !== this.pc) return // getStats를 기다리는 사이 새 연결로 바뀜
    let pair: RTCIceCandidatePairStats | undefined
    st?.forEach((r) => {
      if (r.type === 'transport' && (r as RTCTransportStats).selectedCandidatePairId) pair = st.get((r as RTCTransportStats).selectedCandidatePairId!) as RTCIceCandidatePairStats
    })
    if (st && !pair) st.forEach((r) => { if (r.type === 'candidate-pair' && (r as RTCIceCandidatePairStats).nominated && (r as RTCIceCandidatePairStats).state === 'succeeded') pair = r as RTCIceCandidatePairStats })
    const bytes = pair?.bytesReceived
    const grew = bytes !== undefined && this.rxBytes !== undefined && bytes > this.rxBytes
    this.rxBytes = bytes
    const now = performance.now()
    // 규약 2: rp-ping pong도 살아 있음이지만, rp에서 30초 동안 받은 것이 없으면 pong이 와도 끊는다(서버 tick 10초)
    if (this.dc?.readyState === 'open' && rxDead(this.lastRx, now, grew, this.ping1 ? this.lastPong : 0) && !this.connecting) { this.lastRx = 0; this.lost(tr('rtcLink.noResponseFromThe2', { mac: this.mac })); return }
    if (this.ping1 && pingStale(this.pingSince, this.lastPong, now)) this.pingOff('no-pong') // 서버가 ping1을 껐을 수 있다
    if (!pc || !st) return
    if (pair) {
      const local = st.get(pair.localCandidateId) as { candidateType?: string; address?: string; ip?: string } | undefined
      const remote = st.get(pair.remoteCandidateId) as { candidateType?: string; address?: string; ip?: string } | undefined
      const kinds = [local?.candidateType, remote?.candidateType]
      const path = judgePath(kinds, [local?.address ?? local?.ip, remote?.address ?? remote?.ip]) // 주소는 판정에만(로그·화면에 내지 않음)
      if (path !== this.state.path) this.set({ path })
    }
    this.sendPing()
  }
}

export const link = new RtcLink()
/** 짧은 낱말: 「중계로 연결됨」·「직접 · 같은 네트워크」·「직접 · 인터넷」·모르면 「연결됨」 */
export const pathLabel = (p?: Path) => (p === 'relay' ? tr('rtcLink.relay') : p === 'lan' ? tr('rtcLink.directSameNetwork') : p === 'direct' ? tr('rtcLink.directInternet') : tr('rtcLink.connected'))
/** 휴대폰 머리 줄의 짧은 꼴(DESIGN 「휴대폰 웹 머리 줄」): 「 · 」 앞 낱말만 — 「직접」·「중계」·「연결됨」 */
export const pathShort = (p?: Path) => (p === 'relay' ? tr('rtcLink.relayShort') : p === 'lan' || p === 'direct' ? tr('rtcLink.directShort') : tr('rtcLink.connected'))
/** Mac 이름이 붙는 꼴: 「<Mac>에 중계로 연결됨」·「<Mac>에 직접 연결됨 · 같은 네트워크」·…·「<Mac>에 연결됨」 */
export const pathLabelMac = (mac: string, p?: Path) => tr(p === 'relay' ? 'rtcLink.macRelay' : p === 'lan' ? 'rtcLink.macLan' : p === 'direct' ? 'rtcLink.macWan' : 'rtcLink.macConnected', { mac })
