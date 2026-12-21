// 1.3.0 본인 확인(관문) — 휴대폰 웹 쪽 프레임. 모양은 ③ server/gate.go(설계 문서 「프레임」).
// 모든 메시지는 E2E 채널 안 {t:"gate"}로만 오간다(HTTP 경로 없음). 요청에 id를 붙이면 Mac이 그대로 돌려줘 짝을 맞춘다.
// 화면이 숨겨지면(visibilitychange hidden·pagehide) {op:"lock"}을 보내 그 기기의 15분 유지를 끝낸다.
import { link } from '../rtcLink'

export type GateCode = 'gate-off' | 'gate-none' | 'gate-locked' | 'gate-busy' | 'gate-changed' | 'gate-target' | 'gate-replay' | 'gate-expired' | 'gate-bad' | 'gate-cloned' | 'gate-error' | 'gate-dup' | 'gate-full' | 'gate-mac-only' | 'gate-bad-op' | 'gate-timeout' | 'gate-link'
export interface GateChal { op: 'chal'; cid: string; kind: string; display: string; challenge: string; allow: { id: string; rpId: string }[]; pin: boolean; exp: number }
export interface GateOk { op: 'ok'; kind: string; until: number; held?: boolean }
export interface GateErr { op: 'err'; code: GateCode | string; left?: number }
export type GateReply = GateChal | GateOk | GateErr | { op: string; [k: string]: unknown }
export interface GateEnrollFrame { op: 'enroll'; eid: string; method: 'passkey' | 'pin'; exp: number; options?: PublicKeyOptionsWire }
export interface PublicKeyOptionsWire {
  challenge: string
  rp: { id: string; name: string }
  user: { id: string; name: string; displayName: string }
  pubKeyCredParams: { type: 'public-key'; alg: number }[]
  authenticatorSelection?: AuthenticatorSelectionCriteria
  attestation?: AttestationConveyancePreference
  excludeCredentials?: { type: 'public-key'; id: string }[]
  timeout?: number
}

import { b64uDec, b64uEnc } from './b64u'
export { b64uDec, b64uEnc }

// ---------- 요청·응답 ----------
let seq = 0
const waits = new Map<string, (m: GateReply) => void>()
const enrollFns = new Set<(f: GateEnrollFrame) => void>()
let wired = false
function wire() {
  if (wired) return
  wired = true
  link.onGate((m) => {
    const id = typeof m.id === 'string' ? m.id : undefined
    if (id && waits.has(id)) {
      // 유지 시각은 이 화면이 기다리던 ok에만, 넘기기 전에 반영한다(감사 ④-1·a5-4: 늦은·요청 안 한 ok는 유지 표시를 켜지 않는다)
      if (m.op === 'ok' && typeof m.until === 'number' && (m.kind === 'ssh-open' || m.kind === 'ssh-open-group' || m.kind === undefined)) setHeld(m.until)
      waits.get(id)!(m as unknown as GateReply); waits.delete(id); return
    }
    if (m.op === 'enroll') for (const fn of enrollFns) fn(m as unknown as GateEnrollFrame)
  })
  // 화면이 숨겨지면 유지와 진행 중인 확인·등록을 모두 끝낸다(DESIGN ④, 감사 ④-2). 유지가 없어도 보낸다(서버가 살아 있는 도전값을 취소).
  // 기다리던 답은 gate-hidden으로 끝내, 늦게 온 ok가 숨겨진 화면에서 열기를 이어 가지 않게 한다
  const lock = () => {
    if (lastStatus) lastStatus = { ...lastStatus, hold: {} } // 입력·답하기 유지도 끝(⑦ hold)
    setHeld(0)
    for (const [, f] of waits) f({ op: 'err', code: 'gate-hidden' } as GateReply)
    waits.clear()
    link.sendGate({ op: 'lock' })
  }
  document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'hidden') lock() })
  window.addEventListener('pagehide', lock)
}

/** 프레임 하나를 보내고 같은 id의 답을 기다린다(30초). 채널이 없으면 gate-link */
export function gateAsk(msg: Record<string, unknown>, ms = 30_000): Promise<GateReply> {
  wire()
  const id = `g${++seq}`
  // 숨겨진 동안에는 새 확인을 시작하지 않는다(감사 r3: 숨김 경계). 다시 보이면 사용자가 다시 연다
  if (document.visibilityState === 'hidden') return Promise.resolve({ op: 'err', code: 'gate-hidden' } as GateReply)
  return new Promise((ok) => {
    const timer = window.setTimeout(() => { waits.delete(id); ok({ op: 'err', code: 'gate-timeout' }) }, ms)
    waits.set(id, (m) => { clearTimeout(timer); ok(m) })
    if (!link.sendGate({ ...msg, id })) { clearTimeout(timer); waits.delete(id); ok({ op: 'err', code: 'gate-link' }) }
  })
}

/** Mac 화면이 시작한 등록 안내(op:"enroll")를 듣는다 */
export function onEnroll(fn: (f: GateEnrollFrame) => void) { wire(); enrollFns.add(fn); return () => { enrollFns.delete(fn) } }

// ---------- 유지(15분) 표시: 이 기기 메모리에만. 실제 판정은 Mac ----------
let heldUntil = 0
let gateOff = false
const holdFns = new Set<() => void>()
function setHeld(until: number) { heldUntil = until; for (const fn of holdFns) fn() }
export const heldSshUntil = () => (heldUntil > Date.now() ? heldUntil : 0)
export const onHold = (fn: () => void) => { holdFns.add(fn); return () => { holdFns.delete(fn) } }
/** 본인 확인이 꺼져 있음을 봤다(open 403 phone-ssh-off·gate-none). 휴대폰 「어디서」 원격지 줄을 끈다 */
export const gateSeenOff = () => gateOff
export function markGateOff(off: boolean) { if (gateOff !== off) { gateOff = off; for (const fn of holdFns) fn() } }

export interface GateStatus { enabled: boolean; passkey: boolean; pin: boolean; locked: boolean; left?: number; hold?: Record<string, number> }
let lastStatus: GateStatus | null = null
export const gateStatusNow = () => lastStatus
/** 휴대폰 입력 관문 유지 끝 시각(⑦: ③ status hold {input, answer}, 유닉스 ms). 지났거나 모르면 0 */
export const heldKindUntil = (kind: 'input' | 'answer') => { const u = lastStatus?.hold?.[kind] ?? 0; return u > Date.now() ? u : 0 }
/** 이 기기의 본인 확인 상태(③ op:"status"): 꺼짐·등록 없음이면 원격지 줄을 끄고, 유지 시각을 맞춘다 */
export async function refreshGateStatus(): Promise<GateStatus | null> {
  const r = await gateAsk({ op: 'status' }, 8000)
  if (r.op !== 'status') return null
  const st = r as unknown as GateStatus
  lastStatus = st
  markGateOff(!st.enabled || (!st.passkey && !st.pin))
  setHeld(st.hold?.['ssh-open'] ?? 0) // 듣는 쪽(onHold)에 입력·답하기 유지 바뀜도 같이 알린다
  return st
}

// ---------- 패스키 ----------
/** chal → navigator.credentials.get → answer 본문(passkey) */
export async function passkeyAnswer(ch: GateChal): Promise<Record<string, unknown>> {
  const rpId = ch.allow[0]?.rpId
  const cred = await navigator.credentials.get({
    publicKey: {
      challenge: b64uDec(ch.challenge),
      ...(rpId ? { rpId } : {}),
      allowCredentials: ch.allow.filter((a) => a.rpId === rpId).map((a) => ({ type: 'public-key' as const, id: b64uDec(a.id) })),
      userVerification: 'required',
      timeout: Math.max(10_000, ch.exp - Date.now()),
      // Android Chrome(Google 비밀번호 관리자)·iOS Safari: 이 기기 패스키를 먼저 띄우고 QR(다른 기기) 창을 앞세우지 않는다. 모르는 브라우저는 무시
      hints: ['client-device'],
    } as PublicKeyCredentialRequestOptions,
  }) as PublicKeyCredential | null
  if (!cred) throw new Error('no-credential')
  const r = cred.response as AuthenticatorAssertionResponse
  return {
    id: b64uEnc(cred.rawId),
    clientDataJSON: b64uEnc(r.clientDataJSON),
    authenticatorData: b64uEnc(r.authenticatorData),
    signature: b64uEnc(r.signature),
    ...(r.userHandle ? { userHandle: b64uEnc(r.userHandle) } : {}),
  }
}

/** enroll(passkey) → navigator.credentials.create → {attestationObject, clientDataJSON} */
export async function passkeyCreate(o: PublicKeyOptionsWire): Promise<{ attestationObject: string; clientDataJSON: string }> {
  const cred = await navigator.credentials.create({
    publicKey: {
      challenge: b64uDec(o.challenge),
      rp: o.rp,
      user: { id: b64uDec(o.user.id), name: o.user.name, displayName: o.user.displayName },
      pubKeyCredParams: o.pubKeyCredParams,
      authenticatorSelection: o.authenticatorSelection,
      attestation: o.attestation ?? 'none',
      excludeCredentials: (o.excludeCredentials ?? []).map((c) => ({ type: 'public-key' as const, id: b64uDec(c.id) })),
      timeout: o.timeout,
      hints: ['client-device'],
    } as PublicKeyCredentialCreationOptions,
  }) as PublicKeyCredential | null
  if (!cred) throw new Error('no-credential')
  const r = cred.response as AuthenticatorAttestationResponse
  return { attestationObject: b64uEnc(r.attestationObject), clientDataJSON: b64uEnc(r.clientDataJSON) }
}

export const canPasskey = () => typeof window !== 'undefined' && !!window.PublicKeyCredential && !!navigator.credentials
