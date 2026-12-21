// 효과음 「펀치」(W48, PRODUCT.md 운영 결정 14). 소리 파일은 brand/sounds.mjs가 뽑은 /sounds/punch-<종류>.wav.
//  - 기본 켬: 확인 필요·답을 마침 둘. 나머지는 설정에서 켠다. 전체 끄기와 음량(0~100, 소리 크기는 제곱)
//  - 같은 소리는 3초 안에 한 번만(세션 여럿이 한꺼번에 끝날 때)
//  - 화면을 보고 있을 때만 낸다(브라우저가 자동 재생을 막고, 안 보는 동안은 알림이 맡는다)
//  - 음량을 iOS에서도 지키려고 HTMLAudio가 아니라 WebAudio로 낸다. 브라우저는 사용자가 한 번 누른 뒤에야 소리를 허락한다
//  - 설정은 이 기기에만(localStorage). 메뉴바 앱 알림 소리는 앱이 같은 파일로 따로 낸다
import { useEffect, useRef, useState } from 'react'
import { link } from './rtcLink'
import { RTC } from './live'
import type { Ticket } from './model'
import { soloSessionId } from './SoloSession'
import { inAppWindow } from './appBridge'

const SOLO = typeof location !== 'undefined' && !!soloSessionId()
// 단독 창(W61)은 같은 브라우저(또는 앱)에 본 창이 살아 있을 때만 소리를 끈다(두 번 나지 않게). 본 창이 없으면 단독 창이 낸다.
// 단독 창이 3초마다 묻고 본 창이 답한다(뒤에 숨은 본 창도 메시지는 바로 받는다). 8초 안에 답이 있었으면 본 창이 있다고 본다
let mainSeen = 0
if (typeof BroadcastChannel !== 'undefined' && typeof location !== 'undefined') {
  const bc = new BroadcastChannel('railpunch-main')
  if (SOLO) {
    bc.onmessage = (e) => { if (e.data === 'alive') mainSeen = Date.now(); if (e.data === 'bye') mainSeen = 0 }
    const ask = () => bc.postMessage('ping')
    ask(); setInterval(ask, 3000)
  } else {
    bc.onmessage = (e) => { if (e.data === 'ping') bc.postMessage('alive') }
    bc.postMessage('alive')
    addEventListener('pagehide', () => bc.postMessage('bye'))
  }
}
const mainAlive = () => Date.now() - mainSeen < 8000

export type SoundKind = 'needs' | 'done' | 'msg' | 'sent' | 'up' | 'down' | 'err'
export const SOUND_KINDS: SoundKind[] = ['needs', 'done', 'msg', 'sent', 'up', 'down', 'err']

export interface SoundPrefs { on: boolean; vol: number; kinds: Record<SoundKind, boolean> }
const KEY = 'rp.sound'
const DEFAULT: SoundPrefs = { on: true, vol: 60, kinds: { needs: true, done: true, msg: false, sent: false, up: false, down: false, err: false } }
const AGAIN_MS = 3000

function load(): SoundPrefs {
  try {
    const j = JSON.parse(localStorage.getItem(KEY) ?? 'null') as Partial<SoundPrefs> | null
    if (!j) return DEFAULT
    const vol = Number(j.vol)
    return { on: j.on !== false, vol: Number.isFinite(vol) ? Math.max(0, Math.min(100, vol)) : DEFAULT.vol, kinds: { ...DEFAULT.kinds, ...(j.kinds ?? {}) } }
  } catch { return DEFAULT }
}
let prefs = load()
const subs = new Set<(p: SoundPrefs) => void>()
export function setSoundPrefs(p: SoundPrefs) {
  prefs = p
  try { localStorage.setItem(KEY, JSON.stringify(p)) } catch { /* 사생활 보호 모드 */ }
  for (const f of subs) f(p)
}
export function useSoundPrefs(): SoundPrefs {
  const [p, setP] = useState(prefs)
  useEffect(() => { subs.add(setP); return () => { subs.delete(setP) } }, [])
  return p
}

// ── 소리 내기 ──
let ctx: AudioContext | null = null
const bufs = new Map<SoundKind, Promise<AudioBuffer | null>>()
const lastAt = new Map<SoundKind, number>()

function audio(): AudioContext | null {
  if (!ctx) {
    const C = window.AudioContext ?? (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext
    if (!C) return null
    ctx = new C()
  }
  if (ctx.state === 'suspended') void ctx.resume().catch(() => {})
  return ctx
}
// 처음 누르거나 키를 칠 때 소리를 깨워 둔다(그 전에는 브라우저가 막는다)
if (typeof window !== 'undefined') {
  const wake = () => { audio(); window.removeEventListener('pointerdown', wake); window.removeEventListener('keydown', wake) }
  window.addEventListener('pointerdown', wake)
  window.addEventListener('keydown', wake)
}

function buffer(c: AudioContext, k: SoundKind) {
  let p = bufs.get(k)
  if (!p) {
    p = fetch(`/sounds/punch-${k}.wav`).then((r) => (r.ok ? r.arrayBuffer() : Promise.reject(new Error(String(r.status)))))
      .then((a) => c.decodeAudioData(a)).catch(() => { bufs.delete(k); return null })
    bufs.set(k, p)
  }
  return p
}

/** 소리를 낸다. preview면 설정·화면·3초 규칙을 보지 않는다(설정의 「듣기」) */
export async function playSound(k: SoundKind, opts: { preview?: boolean; vol?: number } = {}) {
  if (!opts.preview) {
    // 세션 하나만 보는 새 창(W61): 앱 안이면 늘 메뉴바 앱에 맡기고(앱 M12 isFront 규칙), 브라우저면 본 창이 살아 있을 때만 끈다
    if (SOLO && (inAppWindow() || mainAlive())) return
    if (!prefs.on || !prefs.kinds[k] || document.visibilityState !== 'visible') return
    const now = Date.now()
    if (now - (lastAt.get(k) ?? 0) < AGAIN_MS) return
    lastAt.set(k, now)
  }
  const c = audio()
  if (!c || c.state !== 'running') return
  const b = await buffer(c, k)
  if (!b) return
  const src = c.createBufferSource()
  src.buffer = b
  const g = c.createGain()
  g.gain.value = ((opts.vol ?? prefs.vol) / 100) ** 2
  src.connect(g).connect(c.destination)
  src.start()
}

// ── 언제 내나 ──
/** 목록이 바뀔 때: 확인 필요가 됨·일하는 중에서 쉬는 중이 됨·안 읽은 메시지가 늘어남. 연결이 끊김·다시 붙음 */
export function useSoundEvents(tickets: Ticket[], liveToken: string | null) {
  const prev = useRef<Map<string, { status: Ticket['status']; unread: number; hooks: boolean }> | null>(null)
  useEffect(() => {
    const now = new Map(tickets.map((t) => [t.id, { status: t.status, unread: t.msgUnread ?? 0, hooks: !!t.hooksTrust }]))
    const before = prev.current
    prev.current = now
    if (!before) return // 처음 받은 목록으로는 소리를 내지 않는다
    for (const [id, s] of now) {
      const b = before.get(id)
      if (!b) continue
      if (s.status === 'needs' && b.status !== 'needs') void playSound('needs')
      else if (s.status === 'idle' && b.status === 'running' && !s.hooks) void playSound('done') // 훅 믿기 필요는 답을 마친 것이 아니다
      if (s.unread > b.unread) void playSound('msg')
    }
  }, [tickets])

  // 연결: 휴대폰은 Mac과의 직접 연결, Mac 화면은 서버 연결. 3초 넘게 끊겨야 「끊김」, 끊김을 냈을 때만 「연결됨」
  const [rtcOpen, setRtcOpen] = useState(link.state.status === 'open')
  useEffect(() => link.onState((s) => setRtcOpen(s.status === 'open')), [])
  const connected = !!liveToken && (liveToken !== RTC || rtcOpen)
  const downSaid = useRef(false)
  const seen = useRef(false)
  useEffect(() => {
    if (connected) {
      seen.current = true
      if (downSaid.current) { downSaid.current = false; void playSound('up') }
      return
    }
    if (!seen.current) return
    const id = window.setTimeout(() => { downSaid.current = true; void playSound('down') }, 3000)
    return () => clearTimeout(id)
  }, [connected])
}
