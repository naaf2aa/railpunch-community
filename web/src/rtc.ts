// 판매용 연결 시제품(휴대폰 쪽). 서버 쪽은 server/rtc.go.
// - Mac에서 열면(토큰 있음): 짝 맺기 QR과 짝 맺은 기기 목록
// - 휴대폰에서 QR로 열면: 열쇠를 만들어 짝을 맺고, WebRTC로 Mac에 직접 붙어 세션 목록과 터미널을 본다
// - 연결 종류(같은 네트워크 / 인터넷 직접 / 중계), 왕복 시간, 다시 붙는 데 걸린 시간, 받은 데이터량을 보여 준다
import qrcode from 'qrcode-generator'
import { LANGS, LANG_NAMES, deviceLang, getLang, initLang, locale, onLangChange, savedLang, switchLang, t as tr, type Lang } from './i18n/core'
import { gateController } from './i18n/langSwap.ts'
import { touchScroll } from './touchScroll'
import { sanitizePaste } from './pasteSafe'
import { DEFAULT_PACK, toXterm } from './termThemes'
import { resolvedTheme, termFont } from './theme'
import { b64, base32, checkDeviceFp, dropPaired, ECDSA, edgePath, LinkError, loadPaired, markJustPaired, pairBase, savePaired, signal, sign, spkiFp, unb64, Wire, type Paired } from './rtcLink'
import { MACHINE, appAfterPair, homeFirst, rtcEntry, rtcTitle } from './pairRules.ts'
import { isStandalone } from './addHome.ts'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { judgePath } from './linkPath'
import { readPairFail } from './pairFail'
import './styles.css'
import './rtc.css'
import { loginFromURL, sessionFetch } from './live'
import { clientField } from './clientInfo.ts'

const $ = <T extends HTMLElement>(id: string) => document.getElementById(id) as T
const STUN: RTCIceServer[] = [{ urls: ['stun:stun.cloudflare.com:3478', 'stun:stun.l.google.com:19302'] }]
// 중계(TURN) 임시 자격은 Mac 서버가 Cloudflare에서 받아 준다. 12시간 동안 다시 쓴다.
let ice: { servers: RTCIceServer[]; until: number } | null = null
async function iceServers(p: Paired): Promise<RTCIceServer[]> {
  if (ice && ice.until > Date.now()) return ice.servers
  try {
    const ts = Date.now()
    const r = await fetch(edgePath('/api/rtc/ice', p), { method: 'POST', credentials: 'include', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ device: p.id, ts, sig: await sign(p.keys, `railpunch-ice\n${ts}`) }) })
    if (!r.ok) throw new Error(String(r.status))
    const servers = (await r.json() as { iceServers: RTCIceServer[] }).iceServers
    ice = { servers, until: Date.now() + 12 * 3600_000 }
    if (servers.some((s) => s.username)) log(tr('rtc.gotRelayServerCredentials'))
    return servers
  } catch (e) {
    log(tr('rtc.couldntGetRelayServer', { message: (e as Error).message }))
    return STUN
  }
}

// ---------- 기록 ----------
function log(text: string) {
  const li = document.createElement('li')
  li.textContent = `${new Date().toLocaleTimeString(locale(), { hour12: false })}  ${text}`
  const ol = $('log')
  ol.prepend(li)
  while (ol.children.length > 30) ol.lastChild?.remove()
}
function setState(text: string, tone: 'off' | 'wait' | 'on' | 'bad') {
  const el = $('state')
  el.textContent = text
  el.dataset.tone = tone
}

// ---------- Mac 쪽: 짝 맺기 QR ----------
async function macMode() {
  $('pairPanel').hidden = false
  setState('Mac', 'on')
  const draw = async () => {
    // 배포판 전용 창(127.0.0.1)에서 base를 그대로 보내면 QR이 휴대폰이 닿지 못하는 주소가 된다(W47). 공개 https일 때만 보낸다
    const base = pairBase()
    const r = await sessionFetch(`/api/rtc/pairing${base ? `?base=${encodeURIComponent(base)}` : ''}`)
    if (!r.ok) { $('qrUrl').textContent = tr('rtc.couldntCreateTheQr', { v: await r.text() }); return }
    const p = await r.json() as { url: string; short: string; fingerprint: string; devices: { id: string; name: string; pairedAt: string; lastSeen?: string }[] }
    const q = qrcode(0, 'M')
    q.addData(p.url)
    q.make()
    $('qr').innerHTML = q.createSvgTag({ cellSize: 6, margin: 2, scalable: true })
    $('short').textContent = p.short.replace(/(\d{3})(\d{3})/, '$1 $2')
    $('fp').textContent = p.fingerprint
    $('qrUrl').textContent = p.url.replace(/#.*/, '#…')
    $('qrUrl').title = p.url
    const ul = $('devices')
    ul.replaceChildren(...(p.devices.length ? p.devices.map((d) => {
      const li = document.createElement('li')
      const seen = d.lastSeen && !d.lastSeen.startsWith('0001') ? tr('rtc.lastConnected', { v: new Date(d.lastSeen).toLocaleString(locale()) }) : tr('rtc.neverConnected')
      li.innerHTML = `<b></b><span></span>`
      li.querySelector('b')!.textContent = d.name
      li.querySelector('span')!.textContent = seen
      const x = document.createElement('button')
      x.className = 'btn btn--ghost btn--sm'
      x.textContent = tr('rtc.disconnect')
      x.onclick = async () => { await sessionFetch(`/api/rtc/devices/${d.id}`, { method: 'DELETE' }); void draw() }
      li.append(x)
      return li
    }) : [Object.assign(document.createElement('li'), { textContent: tr('rtc.noneYet'), className: 'rtc__muted' })]))
  }
  $('qrNew').onclick = () => void draw()
  await draw()
}

// ---------- 휴대폰 쪽: 짝 맺기 ----------
async function pairFromHash(h: URLSearchParams) {
  setState(tr('rtc.pairing'), 'wait')
  const keys = await crypto.subtle.generateKey(ECDSA, false, ['sign', 'verify'])
  const spki = await crypto.subtle.exportKey('spki', keys.publicKey)
  const pub = b64(spki)
  const deviceFp = await spkiFp(spki) // 「이 휴대폰」 지문(짝 정리 1.2.0): 직접 계산하고 서버 deviceFp와 맞춘다
  const name = /iPhone/.test(navigator.userAgent) ? 'iPhone' : /iPad/.test(navigator.userAgent) ? 'iPad' : /Android/.test(navigator.userAgent) ? 'Android' : tr('rtc.browser')
  // QR의 mac=은 Mac 열쇠 지문(16바이트) = Mac id 바이트. pm=1(서버가 Mac별 길일 때 붙임)이면 그 Mac 칸으로 보낸다(W47)
  const qrFp = unb64(h.get('mac') ?? '')
  const via = { macId: qrFp.length === 16 ? base32(qrFp) : undefined, perMac: h.get('pm') === '1' }
  const r = await fetch(edgePath('/api/rtc/pair', via), { method: 'POST', credentials: 'include', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ code: h.get('pair'), pub, name, kind: 'web', ...clientField(navigator.userAgent, navigator.maxTouchPoints, isStandalone()) }) })
  if (!r.ok) { const f = readPairFail(await r.text()); throw new Error(f.key ? tr(`rtcLink.${f.key}`, { machine: MACHINE }) : f.msg) }
  const out = await r.json() as { device: string; macPub: string; perMac?: boolean; deviceFp?: string }
  checkDeviceFp(deviceFp, out.deviceFp)
  // QR에 있던 Mac 열쇠와 서버가 돌려준 열쇠가 같아야 한다(가운데서 바꿔치기 막기)
  const fp = new Uint8Array(await crypto.subtle.digest('SHA-256', unb64(out.macPub))).slice(0, 16)
  const fromQR = unb64(h.get('mac') ?? '')
  if (fromQR.length !== 16 || fp.some((v, i) => v !== fromQR[i])) throw new Error(tr('rtc.theMacKeyDoesnt'))
  await savePaired({ id: out.device, macPub: out.macPub, macName: h.get('name') ?? 'Mac', keys, macId: base32(fp), perMac: out.perMac === true || (via.perMac && out.perMac !== false) })
  markJustPaired()
  history.replaceState(null, '', location.pathname)
  log(tr('rtc.paired', { v: h.get('name') ?? 'Mac' }))
  // Mac 「휴대폰 연결」 창 승인 줄과 같은 순서(이 휴대폰 → 이 Mac)
  const hex = (a: Uint8Array) => Array.from(a, (v) => v.toString(16).padStart(2, '0')).join('').toUpperCase()
  log(`${tr('pairWindow.fpPhone')} ${deviceFp} · ${tr('pairWindow.fpMac')} ${hex(fp.slice(0, 2))}-${hex(fp.slice(2, 4))}`)
}

const svgIc = (size: number, body: string) => `<svg width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${body}</svg>`
/** 짝 맺기 전 언어 고르기(DESIGN, LangPick.tsx와 같은 줄을 React 없이): Lucide Languages + 지금 언어 이름 + ChevronDown, 투명 select.
    고르면 다시 불러오지 않고 그 자리에서 바꾼다(주소를 이미 앱(./)으로 바꿔 둬서 다시 불러오면 QR 짝 번호가 없어진다) */
function langPick(): HTMLElement {
  const lab = document.createElement('label')
  lab.className = 'pair__lang'
  const name = document.createElement('span')
  name.lang = getLang()
  name.textContent = LANG_NAMES[getLang()]
  const sel = document.createElement('select')
  sel.className = 'pair__langSel'
  sel.setAttribute('aria-label', tr('settings.language'))
  const opt = (v: string, text: string, lang?: string) => { const o = document.createElement('option'); o.value = v; o.textContent = text; if (lang) o.lang = lang; return o }
  sel.append(opt('auto', tr('settings.languageAuto', { name: LANG_NAMES[deviceLang()] })), ...LANGS.map((l) => opt(l, LANG_NAMES[l], l)))
  sel.value = savedLang()
  sel.onchange = () => void switchLang(sel.value as Lang | 'auto')
  lab.insertAdjacentHTML('afterbegin', svgIc(14, '<path d="m5 8 6 6"/><path d="m4 14 6-6 2-3"/><path d="M2 5h12"/><path d="M7 2h1"/><path d="m22 22-5-10-5 10"/><path d="M14 18h6"/>'))
  lab.append(name)
  lab.insertAdjacentHTML('beforeend', svgIc(12, '<path d="m6 9 6 6 6-6"/>'))
  lab.append(sel)
  return lab
}

/** rtc.html의 고정 글자(data-t)와 제목을 지금 언어로({fp} 자리에는 원래 있던 지문 요소를 그대로 둔다) */
// entry gate(「먼저 홈 화면에 추가」)면 제목은 앱 이름만(iOS 홈 화면 이름 후보, v1.3.0 rtcTitle). 언어를 바꿔 다시 그릴 때도 같은 제목
function paintStatic(entry: 'gate' | 'test' = 'test') {
  document.title = rtcTitle(entry, tr('rtcPage.directTest'))
  for (const el of document.querySelectorAll<HTMLElement>('[data-t]')) {
    const text = tr(el.dataset.t as Parameters<typeof tr>[0])
    const fp = el.querySelector('#fp')
    if (fp) { const [a, b = ''] = text.split('{fp}'); el.replaceChildren(a, fp, b) } else el.textContent = text
  }
}

/** iPhone 브라우저(홈 화면 앱 아님)에서 QR이 열리면 짝을 맺지 않고 「먼저 홈 화면에 추가」(DESIGN 짝 맺기 정리 ②).
 *  「그래도 이 브라우저에서 짝 맺기」를 누르면 true로 풀린다. QR의 짝 번호는 Safari에서 쓰지 않는다 */
function homeFirstGate(kind: 'ios-safari' | 'ios-other'): Promise<boolean> {
  // 언어를 바꾸면 안내 + 언어 줄을 같은 자리에서 새 언어로 다시 그린다. 「그래도 이 브라우저에서」는 처음 읽어 둔 QR 정보(h)로 그대로 맺는다
  return gateController<HTMLElement>({
    build: (onAnyway) => homeFirstBox(kind, onAnyway),
    mount: (n) => $('app').append(n),
    replace: (old, n) => old.replaceWith(n),
    remove: (n) => n.remove(),
    onLang: (fn) => onLangChange(() => { paintStatic('gate'); fn() }),
  })
}

/** 안내 상자 + 그 아래 언어 줄(한 덩이, display: contents라 .rtc 세로 줄에 그대로 놓인다) */
function homeFirstBox(kind: 'ios-safari' | 'ios-other', onAnyway: () => void): HTMLElement {
  const box = document.createElement('section')
  box.className = 'rtc__panel pair__home'
  const el = (tag: string, cls: string, text?: string) => { const e = document.createElement(tag); e.className = cls; if (text) e.textContent = text; return e }
  box.append(el('h2', 'pair__homeTitle', tr('pairHome.title')), el('p', 'pair__homeText', tr('pairHome.body')))
  const ol = el('ol', 'pair__steps')
  for (const k of [kind === 'ios-other' ? 'pairHome.s1other' : 'pairHome.s1', 'pairHome.s2', 'pairHome.s3', 'pairHome.s4'] as const) {
    const li = el('li', 'pair__step')
    const tx = el('span', '')
    li.append(tx)
    // {icon} 자리: 공유 아이콘(Lucide Share 14px)
    const [a, b] = tr(k, { icon: '{icon}' }).split('{icon}')
    tx.append(a)
    if (b !== undefined) {
      const ic = document.createElement('span')
      ic.className = 'pair__shareIc'
      ic.setAttribute('role', 'img')
      ic.setAttribute('aria-label', tr('pairHome.shareIcon'))
      ic.innerHTML = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 12v8a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-8"/><polyline points="16 6 12 2 8 6"/><line x1="12" x2="12" y1="2" y2="15"/></svg>'
      tx.append(ic, b)
    }
    ol.append(li)
  }
  const anyway = el('button', 'shelp__link pair__anyway', tr('pairHome.anyway')) as HTMLButtonElement
  anyway.type = 'button'
  anyway.onclick = onAnyway
  box.append(ol, el('p', 'pair__homeLast', tr('pairHome.last')), anyway)
  const wrap = document.createElement('div')
  wrap.className = 'pair__homeWrap'
  wrap.append(box, langPick())
  return wrap
}

// ---------- 휴대폰 쪽: 연결 ----------
let paired: Paired | null = null
let pc: RTCPeerConnection | null = null
let dc: RTCDataChannel | null = null
// 이 화면도 본 화면과 같은 기기 열쇠를 쓰므로 v1(양자 내성)이어야 한다(규약 v2 3번). 보내기·받기는 Wire가 맡는다.
let wire: Wire | null = null
let reqId = 0
const pending = new Map<number, (v: { status: number; body: unknown }) => void>()
let current: string | null = null
const offsets = new Map<string, number>()
let bytes = 0
let connecting = false
let wantOpen = true

// 본 화면 터미널(Terminal.tsx)과 같은 테마·글꼴
const term = new Terminal({ fontFamily: "D2Coding, 'Geist Mono Variable', monospace", fontSize: termFont(), convertEol: false, cursorBlink: true, theme: toXterm(DEFAULT_PACK[resolvedTheme()]) })
const fit = new FitAddon()
term.loadAddon(fit)

function send(v: object) {
  if (wire && wire.dc === dc) wire.send(v)
}
function request(method: string, path: string, body?: unknown) {
  return new Promise<{ status: number; body: unknown }>((ok, bad) => {
    if (dc?.readyState !== 'open') return bad(new Error(tr('rtc.notConnected')))
    const id = ++reqId
    pending.set(id, ok)
    send({ t: 'req', id, method, path, body, lang: getLang() })
    setTimeout(() => { if (pending.delete(id)) bad(new Error(tr('rtc.noResponse'))) }, 10000)
  })
}

async function connect(reason: string) {
  if (!paired || connecting) return
  connecting = true
  wantOpen = true
  const t0 = performance.now()
  setState(tr('rtc.connecting'), 'wait')
  try {
    pc?.close()
    const servers = await iceServers(paired)
    const p = new RTCPeerConnection({ iceServers: servers })
    pc = p
    const ch = p.createDataChannel('rp', { ordered: true })
    ch.binaryType = 'arraybuffer'
    dc = ch
    const opened = new Promise<void>((ok, bad) => {
      ch.onopen = () => ok()
      setTimeout(() => bad(new Error(tr('rtc.didntOpenWithin15'))), 15000)
    })
    ch.onmessage = (e) => { if (wire?.dc === ch) wire.receive(e) }
    ch.onclose = () => { if (dc === ch) lost(tr('rtc.channelClosed')) }
    p.onconnectionstatechange = () => {
      if (pc !== p) return
      if (p.connectionState === 'failed' || p.connectionState === 'disconnected') lost(tr('rtc.connection', { connectionState: p.connectionState }))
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
    const me = paired
    let ans: Awaited<ReturnType<typeof signal>>
    try {
      ans = await signal(me, sdp)
    } catch (e) {
      if ((e as LinkError).code === 'unpaired') { paired = null; setState(tr('rtc.notPaired'), 'off') } // Mac에서 짝을 끊었다
      throw e
    }
    const { macMs, codec } = ans
    // 키는 setRemoteDescription 전에 준비한다
    wire?.close()
    wire = new Wire(ch, codec, {
      text: (m, size) => onText(m, size),
      bin: (b) => onBinary(b),
      fail: (why) => { if (dc === ch) lost(why) },
    })
    await p.setRemoteDescription({ type: 'answer', sdp: ans.sdp })
    await opened
    lastPong = performance.now()
    const ms = Math.round(performance.now() - t0)
    $('sRe').textContent = `${ms}ms`
    log(tr('rtc.openedInMsGathering', { reason, ms, gatherMs, macMs }))
    log(tr('rtcLink.pqOn'))
    setState(tr('rtc.connectedDirectlyTo', { macName: paired.macName }), 'on')
    await listSessions()
    if (current) send({ t: 'sub', s: current, off: offsets.get(current) ?? 0 }) // 빠진 출력만 이어 받기
    retry = 0
  } catch (e) {
    log(tr('rtc.connectionFailed', { message: (e as Error).message }))
    // Mac이 잠깐 꺼졌거나 네트워크가 바뀌는 중일 수 있다. 화면이 보이는 동안 1→2→4→8→15초 간격으로 다시 해 본다.
    if (wantOpen && document.visibilityState === 'visible' && !(e as LinkError).stop) {
      const wait = Math.min(15000, 1000 * 2 ** retry++)
      setState(tr('rtc.connectionFailedRetryingIn', { v: Math.round(wait / 1000) }), 'bad')
      clearTimeout(retryTimer)
      retryTimer = window.setTimeout(() => void connect(tr('rtc.retry')), wait)
    } else setState(tr('rtc.connectionFailed2'), 'bad')
  } finally {
    connecting = false
  }
}
let retry = 0
let retryTimer = 0

let lostTimer = 0
function lost(why: string) {
  if (!wantOpen) return
  setState(tr('rtc.disconnectedReconnecting'), 'wait')
  log(why)
  clearTimeout(lostTimer)
  // 연결이 죽어도 데이터 채널은 한동안 "열림"으로 남는다. 채널 상태가 아니라 이 신호를 믿고 새로 붙는다.
  const dead = pc
  dc = null
  lostTimer = window.setTimeout(() => {
    if (document.visibilityState !== 'visible') return
    if (pc === dead) dead?.close()
    void connect(tr('rtc.reconnect'))
  }, 300)
}

function onText(m: Record<string, any>, size: number) { // eslint-disable-line @typescript-eslint/no-explicit-any
  {
    bytes += size
    if (m.t === 'res') pending.get(m.id)?.({ status: m.status, body: m.body }), pending.delete(m.id)
    else if (m.t === 'pong') { lastPong = performance.now(); $('sRtt').textContent = `${Math.round(performance.now() - m.ts)}ms` }
    else if (m.t === 'exit' && m.s === current) term.write(`\r\n\x1b[2m[${tr('rtc.sessionEnded')}]\x1b[0m\r\n`)
  }
}

function onBinary(buf: Uint8Array) {
  bytes += buf.length
  if (buf[0] !== 0x6f) return
  const n = buf[1]
  const id = new TextDecoder().decode(buf.subarray(2, 2 + n))
  const end = Number(new DataView(buf.buffer, buf.byteOffset + 2 + n, 8).getBigUint64(0))
  offsets.set(id, end)
  if (id === current) term.write(buf.subarray(10 + n))
}

async function listSessions() {
  const r = await request('GET', '/api/sessions')
  const ss = (r.body as { id: string; agent: string; exited: boolean; state?: string; meta?: { id?: string; text?: string } }[]).filter((s) => !s.exited)
  const ul = $('sessions')
  ul.replaceChildren(...(ss.length ? ss.map((s) => {
    const b = document.createElement('button')
    b.className = `rtc__sess${s.id === current ? ' rtc__sess--on' : ''}`
    b.innerHTML = '<b></b><span></span>'
    b.querySelector('b')!.textContent = s.meta?.id ?? s.id
    b.querySelector('span')!.textContent = s.meta?.text ?? s.agent
    b.onclick = () => open(s.id)
    const li = document.createElement('li')
    li.append(b)
    return li
  }) : [Object.assign(document.createElement('li'), { textContent: tr('rtc.noOpenSessions'), className: 'rtc__muted' })]))
}

function open(id: string) {
  if (current) send({ t: 'unsub', s: current })
  current = id
  term.reset()
  offsets.set(id, 0)
  send({ t: 'sub', s: id, off: 0 })
  fit.fit()
  send({ t: 'resize', s: id, c: term.cols, r: term.rows, f: true })
  void listSessions()
}

let lastPong = 0
async function stats() {
  // 확인 신호: 2초마다 묻고 5초 넘게 답이 없으면 끊긴 것으로 본다(Mac이 꺼졌거나 네트워크가 바뀜)
  if (dc?.readyState === 'open' && lastPong && performance.now() - lastPong > 5000 && !connecting) { lastPong = 0; lost(tr('rtc.noResponseFromMac')) ; return }
  if (!pc || pc.connectionState !== 'connected') return
  const st = await pc.getStats()
  let pair: RTCIceCandidatePairStats | undefined
  st.forEach((r) => {
    if (r.type === 'transport' && (r as RTCTransportStats).selectedCandidatePairId) pair = st.get((r as RTCTransportStats).selectedCandidatePairId!) as RTCIceCandidatePairStats
  })
  if (!pair) st.forEach((r) => { if (r.type === 'candidate-pair' && (r as RTCIceCandidatePairStats).nominated && (r as RTCIceCandidatePairStats).state === 'succeeded') pair = r as RTCIceCandidatePairStats })
  if (pair) {
    const local = st.get(pair.localCandidateId) as { candidateType?: string; protocol?: string; address?: string; ip?: string } | undefined
    const remote = st.get(pair.remoteCandidateId) as { candidateType?: string; address?: string; ip?: string } | undefined
    const kinds = [local?.candidateType, remote?.candidateType]
    const path = judgePath(kinds, [local?.address ?? local?.ip, remote?.address ?? remote?.ip]) // 주소는 판정에만(로그·화면에 내지 않음)
    $('sPath').textContent = path === 'relay' ? tr('rtc.relay') : path === 'lan' ? tr('rtc.directSameNetwork') : path === 'direct' ? tr('rtc.directInternet') : tr('rtc.connected')
  }
  $('sBytes').textContent = bytes > 1e6 ? `${(bytes / 1e6).toFixed(2)}MB` : `${(bytes / 1e3).toFixed(1)}KB`
  send({ t: 'ping', ts: performance.now() })
}

async function phoneMode() {
  $('phonePanel').hidden = false
  term.open($('term'))
  // 붙여넣기 정리(pasteSafe): 제어 문자가 있을 때만 가로채 지운 글로 붙인다. 깨끗한 글은 xterm 그대로
  $('term').addEventListener('paste', (e) => {
    const text = e.clipboardData?.getData('text/plain') ?? ''
    const clean = sanitizePaste(text)
    if (clean !== text) { e.preventDefault(); e.stopPropagation(); if (clean) term.paste(clean) }
  }, true)
  touchScroll(term, $('term'))
  fit.fit()
  term.onData((d) => current && send({ t: 'in', s: current, d }))
  window.addEventListener('resize', () => { fit.fit(); if (current) send({ t: 'resize', s: current, c: term.cols, r: term.rows }) })
  $('connect').onclick = () => void connect(tr('rtc.connect'))
  $('drop').onclick = () => { log(tr('rtc.disconnectTest')); pc?.close(); dc = null; lost(tr('rtc.disconnectedOnPurpose')) }
  // 짝 끊기(12/12 i7): 그 전에는 이 기기만 지우고 Mac에 알리지 않아 Mac 「휴대폰 연결」 목록에 줄·알림 구독이 남았다.
  // 연결을 열어(8초까지) POST /api/rtc/leave를 보내고 실패하면 두 번 더(1초 간격). 끝내 못 보내도 이 기기 짝 끊기는 끝내고 안내 한 줄
  $('unpair').onclick = async () => {
    const btn = $('unpair') as HTMLButtonElement
    btn.disabled = true
    let told = false
    const had = !!paired
    if (had) {
      log(tr('rtc.leaving'))
      if (dc?.readyState !== 'open') void connect(tr('rtc.connect'))
      for (let i = 0; i < 3 && !told; i++) {
        const until = Date.now() + (i === 0 ? 8000 : 4000)
        if (i > 0) await new Promise((r) => setTimeout(r, 1000))
        while (dc?.readyState !== 'open' && Date.now() < until) await new Promise((r) => setTimeout(r, 200))
        try { told = (await request('POST', '/api/rtc/leave')).status === 200 } catch { /* 다시 */ }
      }
    }
    wantOpen = false; pc?.close(); await dropPaired(); paired = null; setState(tr('rtc.notPaired'), 'off')
    log(tr('rtc.unpairedScanTheQr'))
    if (had && !told) log(tr('rtc.leaveUntold'))
    btn.disabled = false
  }
  // 아이폰은 앱을 내리면 연결을 끊는다. 다시 보이면 바로 다시 붙는다.
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible' && paired && dc?.readyState !== 'open') void connect(tr('rtc.screenBack'))
  })
  setInterval(() => void stats(), 2000)
  if (paired) void connect(tr('rtc.firstConnection'))
  else setState(tr('rtc.notPairedScanThe'), 'off')
}

async function main() {
  await initLang()
  paintStatic() // rtc.html의 고정 글자: data-t 키로 바꾼다({fp} 자리에는 원래 있던 지문 요소를 그대로 둔다)
  const h = new URLSearchParams(location.hash.slice(1))
  const app = appAfterPair(location.href)
  const standalone = isStandalone()
  paired = (await loadPaired()) ?? null
  try { await loginFromURL() } catch { /* 짝 기기는 아래에서 계속한다 */ }
  // 홈 화면 앱에서만 Mac 화면인지 미리 본다.
  const macHere = standalone ? await sessionFetch('/api/sessions').then((r) => r.ok, () => false) : false
  const entry = rtcEntry({ pair: !!h.get('pair'), home: homeFirst(navigator.userAgent, standalone), standalone, paired: !!paired, mac: macHere })
  // 홈 화면 앱으로 rtc.html이 열렸으면(iOS가 홈 화면에 추가할 때의 주소를 저장한 옛 아이콘) 앱으로: 짝이 있으면 붙고, 없으면 앱에서 6자리를 넣는다
  if (entry === 'app') { location.replace(app); return }
  try {
    if (entry === 'gate' || entry === 'pair') {
      if (entry === 'gate') {
        // 「먼저 홈 화면에 추가」: 주소를 앱으로 바꿔 둔다. iOS가 지금 주소를 저장해도 아이콘은 앱(./)으로 열리고, 일회용 짝 번호가 아이콘에 남지 않는다.
        // 「그래도 이 브라우저에서 짝 맺기」는 이미 읽어 둔 h로 맺는다. 제목도 앱 이름으로(iOS 홈 화면 이름 후보, rtc.html 머리에 manifest·아이콘이 있음)
        history.replaceState(null, '', app)
        document.title = rtcTitle(entry, tr('rtcPage.directTest'))
        await homeFirstGate(homeFirst(navigator.userAgent, standalone)!)
      }
      await pairFromHash(h)
      // QR로 열었으면 짝 맺기 뒤 제품 메인(앱)으로 간다. replace라 뒤로 가기가 다시 짝 맺기로 돌지 않는다(QR 주소는 iOS 앱·옛 QR 때문에 그대로)
      location.replace(app)
      return
    }
  } catch (e) {
    setState(tr('rtc.pairingFailed'), 'bad')
    $('phonePanel').hidden = false
    log(tr('rtc.pairingFailed2', { message: (e as Error).message }))
    // 홈 화면 앱에서 짝이 안 되면(번호가 쓰였거나 5분이 지남) 앱으로 가는 길: 앱에서 새 6자리를 넣는다
    if (standalone) {
      const go = document.createElement('button')
      go.type = 'button'
      go.className = 'btn btn--primary btn--sm'
      go.textContent = tr('pairScreen.openRailpunch')
      go.onclick = () => location.replace(app)
      $('phonePanel').prepend(go)
    }
    return
  }
  const macSession = (await sessionFetch('/api/sessions')).ok
  // 이 Mac에서(토큰이 있고 짝을 맺은 적 없음) 열면 QR, 아니면 휴대폰 화면
  if (macSession && !paired && !h.get('phone')) await macMode()
  else await phoneMode()
}
void main()
