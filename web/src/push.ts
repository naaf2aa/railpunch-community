// 휴대폰·브라우저 웹 푸시 켜기/끄기. 서비스 워커는 public/sw.js.
// 아이폰은 https 주소에서 홈 화면에 추가한 Railpunch 앱이어야 알림을 받을 수 있다.

import { call as live, RTC } from './live'
import { t } from './i18n/core'
import { link } from './rtcLink'

export type PushState = 'unsupported' | 'needs-install' | 'off' | 'on' | 'denied'

const supported = () => 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window
const isIOS = () => /iPhone|iPad|iPod/.test(navigator.userAgent)
const standalone = () => window.matchMedia('(display-mode: standalone)').matches || (navigator as { standalone?: boolean }).standalone === true

export function registerSW() {
  if (!('serviceWorker' in navigator)) return
  void navigator.serviceWorker.register('/sw.js').catch(() => {})
}

export async function pushState(): Promise<PushState> {
  if (!supported()) return isIOS() && !standalone() ? 'needs-install' : 'unsupported'
  if (Notification.permission === 'denied') return 'denied'
  const reg = await navigator.serviceWorker.getRegistration()
  const sub = await reg?.pushManager.getSubscription()
  return sub ? 'on' : 'off'
}

function keyBytes(base64: string) {
  const pad = '='.repeat((4 - (base64.length % 4)) % 4)
  const raw = atob((base64 + pad).replace(/-/g, '+').replace(/_/g, '/'))
  return Uint8Array.from(raw, (c) => c.charCodeAt(0))
}

async function call(tk: string, path: string, body?: unknown) {
  return live<{ key: string }>(tk, path, body === undefined ? undefined : { method: 'POST', body: JSON.stringify(body) })
}

export async function enablePush(tk: string): Promise<PushState> {
  if (!supported()) return pushState()
  const perm = await Notification.requestPermission()
  if (perm !== 'granted') return perm === 'denied' ? 'denied' : 'off'
  const reg = await navigator.serviceWorker.register('/sw.js')
  await navigator.serviceWorker.ready
  const { key } = await call(tk, '/api/push/key')
  const sub = (await reg.pushManager.getSubscription()) ?? (await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: keyBytes(key) }))
  try { localStorage.setItem(WANTED, '1') } catch { /* 저장소 없음 */ }
  // 양자 내성 채널이 열려 있으면 채널로 올린다: 서버는 채널로 온 구독만 이 기기(알림 열쇠)에 잇는다(W26)
  const pq = onPQ()
  await call(pq ? RTC : tk, '/api/push/subscribe', sub.toJSON())
  if (pq) setLinkErr(null)
  return 'on'
}

const onPQ = () => link.state.status === 'open' && !!link.state.pq
const LINKED = 'rp.pushLinked'
const WANTED = 'rp.pushWanted' // 이 앱에서 알림을 켰다(끄면 지운다). 구독이 사라졌을 때 다시 만들지 정한다(W30)

// 알림 구독을 기기에 잇지 못한 까닭(W30). 설정의 알림 줄이 「알림 연결 안 됨 · 다시 켜기」로 보여 준다
let linkErr: string | null = null
const linkFns = new Set<(e: string | null) => void>()
function setLinkErr(e: string | null) { linkErr = e; for (const f of linkFns) f(e) }
export function onPushLink(fn: (e: string | null) => void) { linkFns.add(fn); fn(linkErr); return () => { linkFns.delete(fn) } }

/** 양자 내성 채널이 열릴 때까지 기다린다. 서버는 채널이 열리자마자 pushkey를 보내 status 'open'보다 먼저 올 수 있다(W30 ①) */
function waitPQ(ms: number): Promise<boolean> {
  if (onPQ()) return Promise.resolve(true)
  return new Promise((done) => {
    let off = () => {}
    const tm = window.setTimeout(() => { off(); done(false) }, ms)
    off = link.onState(() => { if (onPQ()) { window.clearTimeout(tm); queueMicrotask(() => off()); done(true) } })
  })
}

/** 알림 열쇠(kid)를 v1 채널로 받은 뒤: 이 브라우저에 푸시 구독이 있으면 채널로 한 번 다시 올려 서버가 구독을 기기에 잇게 한다.
 *  그래야 웹 알림이 그 기기 열쇠로 감싸여 나간다(S5). kid·endpoint가 같으면 다시 하지 않는다(W26). */
export async function relinkPush(kid: unknown) {
  if (!supported()) return
  if (!(await waitPQ(15000))) { link.log(t('push.logNoPQ')); setLinkErr(t('push.logNoPQ')); return }
  const reg = await navigator.serviceWorker.getRegistration()
  let sub = await reg?.pushManager.getSubscription()
  if (!sub) {
    // 이 앱에서 켰고 권한도 있는데 구독만 사라졌으면(짝 다시 맺기·홈 화면 앱 새로 추가) 사용자 동작 없이 다시 만든다(W30 ②)
    let wanted = false
    try { wanted = localStorage.getItem(WANTED) === '1' } catch { /* 없음 */ }
    if (!reg || !wanted || Notification.permission !== 'granted') { link.log(t('push.logNoSub')); return }
    const { key } = await call(RTC, '/api/push/key')
    sub = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: keyBytes(key) })
    link.log(t('push.logResubscribed'))
  }
  const mark = `${String(kid)}|${sub.endpoint}`
  try { if (localStorage.getItem(LINKED) === mark) { setLinkErr(null); return } } catch { /* 저장소 없음: 그냥 올린다 */ }
  await call(RTC, '/api/push/subscribe', sub.toJSON())
  try { localStorage.setItem(LINKED, mark) } catch { /* 다음에 한 번 더 올라가도 서버에서 겹치지 않는다 */ }
  setLinkErr(null)
  link.log(t('push.logLinked'))
}

/** relinkPush 실패를 삼키지 않는다: 연결 기록 한 줄 + 설정 알림 줄(W30 ③) */
export function relinkFailed(e: unknown) {
  const msg = (e as Error)?.message ?? String(e)
  link.log(t('push.logFailed', { message: msg }))
  setLinkErr(msg)
}

export async function disablePush(tk: string): Promise<PushState> {
  const reg = await navigator.serviceWorker.getRegistration()
  const sub = await reg?.pushManager.getSubscription()
  try { localStorage.removeItem(WANTED); localStorage.removeItem(LINKED) } catch { /* 없음 */ }
  setLinkErr(null)
  if (sub) {
    await call(tk, '/api/push/unsubscribe', { endpoint: sub.endpoint }).catch(() => {})
    await sub.unsubscribe()
  }
  return 'off'
}

export const testPush = (tk: string) => call(tk, '/api/push/test', {})
