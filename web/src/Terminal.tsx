import { useEffect, useRef, useState } from 'react'
import { Terminal as XTerm } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { onKeyboard } from './viewport'
import { remoteApi } from './remote/api'
import { attachErrText } from './remote/useRemoteOpen'
import { collectDrop, folderPath, newGroup, overGroupLimit, pathLine, pickFiles, pool, type Dropped } from './termDrop'
import { Unicode11Addon } from '@xterm/addon-unicode11'
import { WebglAddon } from '@xterm/addon-webgl'
import { WebLinksAddon } from '@xterm/addon-web-links'
import { canReveal, filePath, findPaths, linkHint, openLink, revealInFinder } from './termLinks'
import { linkableRefs } from './sessionRefs'
import '@xterm/xterm/css/xterm.css'
import 'd2coding/d2coding-full.css'
import './termGlyphs.css' // 동그라미 숫자 한 칸 맞춤(d2coding 뒤에 와야 한다)
import { RTC, api, wsURL } from './live'
import { phoneSubKey } from './viaPhone.ts'
import { sizeAct, SIZE_SOON_MS } from './termSize'
import { atBufferBottom, findPin, pinAt, pinFallback, pinDeadline, SCROLLBACK_LINES, type Pin } from './scrollPin'
import { link } from './rtcLink'
import { touchInput } from './touchInput'
import { startKeylog } from './keylog'
import { ReplaceTracker } from './imeReplace'
import { resolvedTheme, termFont } from './theme'
import { shellTheme, syncClaudeTheme, themeAgents } from './shellTheme'
import { DEFAULT_PACK, toXterm } from './termThemes'
import { touchScroll } from './touchScroll'
import { t } from './i18n/core'
import { sanitizePaste } from './pasteSafe'
import { PREVIEW_BUILD, splitRemote } from './model'

type Conn = 'connecting' | 'open' | 'retrying' | 'exited'

const FONT = "'RP Term', D2Coding, 'Geist Mono Variable', monospace" // RP Term = D2Coding + 동그라미 숫자 한 칸 맞춤(termGlyphs.css)

// 12/4 개편: 화면 토큰(vercel-monochrome)과 같은 바탕·글자·선택 색(termThemes.ts DEFAULT_PACK)
const THEME = toXterm(DEFAULT_PACK.light)
const THEME_DARK = toXterm(DEFAULT_PACK.dark)
const themeNow = () => (resolvedTheme() === 'dark' ? THEME_DARK : THEME)

/** 서버 세션에 붙는 진짜 터미널. 끊기면 다시 붙고, 서버가 최근 출력을 다시 보내 준다. */
/** 화면 밖에서 터미널에 키를 보내는 손잡이(전체화면 떠 있는 메뉴의 방향키 등) */
export type TermKey = 'up' | 'down' | 'left' | 'right' | 'esc' | 'tab' | 'enter' | 'ctrlc'
/** 세션 가리키기(1.4.1, DESIGN 「### 세션 가리키기」): 글 속 세션 번호를 링크로.
 *  look: 링크로 만들 번호면 툴팁 글(「{번호} · {작업 이름}」), 아니면 null(목록에 없음·자기 번호).
 *  open: 누름. at은 누른 글자 줄의 화면 좌표(메뉴를 그 아래 4px에), direct는 ⌘·Ctrl-클릭, back은 터미널로 초점 돌리기 */
export interface TermPoint {
  look: (id: string) => string | null
  open: (id: string, at: { x: number; top: number; bottom: number }, direct: boolean, back: () => void) => void
}
export interface TermCtl { key: (k: TermKey) => void; focus: () => void; text: () => string; paste: () => void }

/** shell: 셸 세션이면 설정에서 고른 Ghostty 테마를 입힌다(Claude·Codex 세션은 화면 색 그대로). */
/** fileIn: file:// 링크의 절대 경로가 이 세션 프로젝트 안이면 파일 칸에서 여는 함수를, 밖이면 null(W53). 없으면 경로 복사만 */
export function LiveTerminal({ token, sessionId, onExit, ctl, shell = false, codex = false, fileIn, onLink, remote = false, decideWait = false, point }: { token: string; sessionId: string; onExit: () => void; ctl?: { current: TermCtl | null }; shell?: boolean; codex?: boolean; fileIn?: (abs: string) => (() => void) | null
  /** 원격 세션(1.3.0): 붙인 파일은 Mac에 올린 뒤 SFTP로 원격 /tmp에(③ remote-attach), 입력 줄에는 원격 경로 */
  remote?: boolean
  /** 중대 결정을 기다리는 중(DESIGN): Esc·Ctrl-C만 보낸다(서버도 그 밖은 버림) */
  decideWait?: boolean
  /** 세션 가리키기(1.4.1): 없으면 세션 번호를 링크로 만들지 않는다 */
  point?: TermPoint
  /** 다른 Mac 세션(여러 Mac): 다리 웹소켓이 알려 주는 일꾼 연결(online·offline). 끊긴 동안 입력은 보내지 않는다(서버도 버림) */
  onLink?: (state: 'online' | 'offline') => void }) {
  const host = useRef<HTMLDivElement>(null)
  const decideRef = useRef(decideWait)
  decideRef.current = decideWait
  const [conn, setConn] = useState<Conn>('connecting')
  const [copied, setCopied] = useState<string | null>(null)
  const [mouseTracking, setMouseTracking] = useState(false)
  const mac = /Mac/.test(navigator.platform)
  // 파일 붙이기·놓기 진행(W41 ③): 올리는 중이면 n개, 끝나면 잠깐 안내나 서버 문장
  const [up, setUp] = useState<{ text: string; err?: boolean } | null>(null)
  // 조작권: 다른 기기가 조작 중이면 화면을 흐리게 하고 '여기에서 조작하기'를 보인다(server/control.go)
  const [control, setControl] = useState<{ owner: string; you: boolean } | null>(null)
  const takeRef = useRef<() => void>(() => {})
  const exitRef = useRef(onExit)
  exitRef.current = onExit
  const linkRef = useRef(onLink)
  linkRef.current = onLink
  const fileRef = useRef(fileIn)
  fileRef.current = fileIn
  const pointRef = useRef(point)
  pointRef.current = point

  useEffect(() => {
    const el = host.current
    if (!el) return
    setMouseTracking(false)
    const term = new XTerm({
      // 한글이 정확히 2칸, 영문이 1칸인 코딩 글꼴이라 글자 사이가 벌어지지 않는다.
      fontFamily: FONT,
      fontSize: termFont(),
      lineHeight: 1.25,
      cursorBlink: true,
      allowProposedApi: true,
      scrollback: SCROLLBACK_LINES,
      // 앱이 마우스를 받는 중(Claude Code 전체화면 등)에도 ⌥를 누르고 끌면 터미널이 직접 고른다.
      macOptionClickForcesSelection: true,
      theme: themeNow(),
    })
    const fit = new FitAddon()
    term.loadAddon(fit)
    const uni = new Unicode11Addon()
    term.loadAddon(uni)
    term.unicode.activeVersion = '11' // 한글을 2칸으로 센다.
    // 터미널 안의 주소(아티팩트 등)를 누르면 새 탭으로 연다.
    term.loadAddon(new WebLinksAddon((_e, uri) => { openLink(uri) }))
    term.open(el)
    // 키 기록 시험(?keylog=1일 때만, keylog.ts): 화면 칸에만 모은다
    const klog = startKeylog(term)
    const klogData = klog ? term.onData(klog.data) : null
    // OSC 8 링크(Claude Code 등, W53): xterm 기본 처리(confirm + 빈 창)를 쓰지 않고 바로 연다. 올리면 실제 주소를 보인다
    const tip = document.createElement('div')
    tip.className = 'term__link xterm-hover'
    tip.hidden = true
    term.element?.appendChild(tip)
    term.options.linkHandler = {
      allowNonHttpProtocols: true, // mailto도 받고, 거르기는 safeLink가 한다
      activate: (_e, uri) => {
        const p = filePath(uri)
        if (p === null) openLink(uri)
        else fileAct(p)
      },
      hover: (e, uri) => {
        const p = filePath(uri)
        showTip(e, p !== null ? fileHint(p) : linkHint(uri), uri)
      },
      leave: () => { tip.hidden = true },
    }
    // 글자 속 절대 경로(/Users/…/a.ts:12)도 같은 규칙으로(W53). 한글은 2칸이라 글자 위치를 칸 위치로 바꿔 센다
    // 줄 글자와 글자마다 칸(1부터). 경로 링크·세션 번호 링크가 같이 쓴다
    const lineText = (y: number) => {
      const line = term.buffer.active.getLine(y - 1)
      if (!line) return null
      let text = ''
      const col: number[] = []
      for (let x = 0; x < line.length; x++) {
        const c = line.getCell(x)
        if (!c || c.getWidth() === 0) continue
        const ch = c.getChars() || ' '
        for (let i = 0; i < ch.length; i++) col.push(x + 1)
        text += ch
      }
      const range = (start: number, end: number, y: number) => ({ start: { x: col[start], y }, end: { x: col[end - 1] + (line.getCell(col[end - 1] - 1)?.getWidth() ?? 1) - 1, y } })
      return { text, range }
    }
    const pathLinks = term.registerLinkProvider({
      provideLinks: (y, cb) => {
        const lt = lineText(y)
        if (!lt) { cb(undefined); return }
        const found = findPaths(lt.text)
        if (!found.length) { cb(undefined); return }
        cb(found.map((f) => ({
          text: f.path,
          range: lt.range(f.start, f.end, y),
          decorations: { underline: true, pointerCursor: true },
          activate: () => fileAct(f.path),
          hover: (e: MouseEvent) => showTip(e, fileHint(f.path), f.path),
          leave: () => { tip.hidden = true },
        })))
      },
    })
    // 세션 번호(1.4.1 세션 가리키기): 경로 링크와 같은 모양(밑줄·손가락, 글자 색 그대로). 목록에 있는 번호만
    const sessLinks = term.registerLinkProvider({
      provideLinks: (y, cb) => {
        const pt = pointRef.current
        const lt = pt ? lineText(y) : null
        if (!pt || !lt) { cb(undefined); return }
        const found = linkableRefs(lt.text, (id) => pt.look(id) !== null).map((r) => ({ r, hint: pt.look(r.id) ?? r.id }))
        if (!found.length) { cb(undefined); return }
        cb(found.map(({ r, hint }) => ({
          text: r.id,
          range: lt.range(r.start, r.end, y),
          decorations: { underline: true, pointerCursor: true },
          activate: (e: MouseEvent) => { tip.hidden = true; pointRef.current?.open(r.id, rowAt(e, y), e.metaKey || e.ctrlKey, () => term.focus()) },
          hover: (e: MouseEvent) => showTip(e, hint, r.id),
          leave: () => { tip.hidden = true },
        })))
      },
    })
    // 누른 글자 줄의 화면 위·아래(메뉴를 그 아래 4px에, 넘치면 위로)
    function rowAt(e: MouseEvent, y: number) {
      const scr = term.element?.querySelector('.xterm-screen')?.getBoundingClientRect()
      if (!scr) return { x: e.clientX, top: e.clientY - 8, bottom: e.clientY + 8 }
      const h = scr.height / term.rows
      const top = scr.top + (y - 1 - term.buffer.active.viewportY) * h
      return { x: e.clientX, top, bottom: top + h }
    }
    // 파일은 실행·열지 않는다: 프로젝트 안이면 파일 칸, 밖이면 전용 창에서만 Finder에서 보여 주기, 그 밖은 경로 복사
    function fileAct(p: string) {
      const open = fileRef.current?.(p)
      if (open) open()
      else if (!revealInFinder(p)) copyText(p, t('terminal.pathCopied'))
    }
    function fileHint(p: string) {
      return `${p} · ${t(fileRef.current?.(p) ? 'terminal.linkFiles' : canReveal() ? 'terminal.linkReveal' : 'terminal.linkCopy')}`
    }
    function showTip(e: MouseEvent, hint: string | null, raw: string) {
        tip.textContent = hint ?? `${raw.slice(0, 200)} · ${t('terminal.linkBlocked')}`
        tip.classList.toggle('term__link--no', !hint)
        const box = term.element?.getBoundingClientRect()
        if (!box) return
        tip.hidden = false
        const x = Math.max(0, Math.min(e.clientX - box.left, box.width - tip.offsetWidth - 4))
        const y = e.clientY - box.top + 18 + tip.offsetHeight > box.height ? e.clientY - box.top - tip.offsetHeight - 10 : e.clientY - box.top + 18
        tip.style.transform = `translate(${Math.round(x)}px, ${Math.round(y)}px)`
    }
    const untouch = touchScroll(term, el) // 휴대폰: 화면을 끌면 지난 출력 스크롤
    // 호스트 시험판은 원격·소프트웨어 GPU에서 빈 화면이 될 수 있어 기본 DOM 렌더러를 쓴다.
    if (!PREVIEW_BUILD) try {
      const gl = new WebglAddon()
      gl.onContextLoss(() => gl.dispose())
      term.loadAddon(gl)
    } catch {
      /* WebGL이 안 되면 기본 그리기로 */
    }

    let ws: WebSocket | null = null
    let closed = false
    let exited = false
    let linkOff = false // 다른 Mac 세션: 일꾼 연결이 끊김(다리가 {type:"link"}로 알림)
    let retry = 0
    let timer = 0
    const enc = new TextEncoder()
    // 위로 올려 읽던 자리(scrollPin.ts, 아래 ED3 처리). 새로 그리기(reset)에서는 버린다
    let pin: Pin | null = null
    let cancelDeadline: (() => void) | null = null
    const unpin = () => { pin = null; cancelDeadline?.(); cancelDeadline = null }

    // 글꼴이 늦게 오면 칸 크기를 다시 잰다.
    void Promise.all([document.fonts.load("400 14.5px 'RP Term'", '가a①'), document.fonts.load("700 14.5px 'RP Term'", '가a①')]).then(() => { // i18n-ok
      if (closed) return
      term.options.fontFamily = 'monospace' // 같은 값이면 다시 재지 않아서 한 번 바꿨다 되돌린다.
      term.options.fontFamily = FONT
      fit.fit()
      sendSize()
    })


    // W60: 다시 보내는 최근 출력(replay)은 화면만 그리고 OSC 52(클립보드)는 늘 버린다.
    // Mac 화면(WebSocket)은 붙은 뒤 첫 바이너리 묶음이 서버의 최근 출력 전체, 휴대폰(데이터 채널)은 끝 표시가 없어 구독·새로 그리기 직후 1.5초를 그 구간으로 본다
    let replaying = 0 // 아직 xterm이 다 처리하지 않은 replay 묶음 수
    let replayUntil = 0
    const writeOut = (b: Uint8Array | string, replay: boolean) => {
      if (!replay) { term.write(b); return }
      replaying++
      term.write(b, () => { replaying-- })
    }
    const inReplay = () => replaying > 0

    // 휴대폰 직접 연결: 데이터 채널로 출력을 받고, 끊겨도 받은 위치부터 이어 받는다(다시 그리기 없음).
    let rtc: ReturnType<typeof link.subscribe> | null = null
    // 보낸 크기(termSize.ts 판정용). 명시적 보내기도 여기 적고 미뤄 둔 것·묶는 중인 것을 지운다
    let sentCols = 0, sentRows = 0, sizeHeld = false, sizeSoon = 0
    function sendSize(force = false) {
      sentCols = term.cols; sentRows = term.rows; sizeHeld = false; window.clearTimeout(sizeSoon)
      if (rtc) rtc.resize(term.cols, term.rows, force)
      else if (ws?.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }))
    }
    const openRTC = () => {
      replayUntil = Date.now() + 1500
      // 다른 Mac 세션(⑦): 주인을 거쳐 s="<mac>/<id>"로 받는다. 다리 끊김·붙음은 {t:"link"}로(주인이 sub를 다시 건다)
      rtc = link.subscribe(phoneSubKey(sessionId), (b) => writeOut(b, Date.now() < replayUntil), () => {
        exited = true
        setConn('exited')
        exitRef.current()
      }, () => { unpin(); term.reset(); replayUntil = Date.now() + 1500 }, onCtl, (st) => { linkOff = st === 'offline'; linkRef.current?.(st) })
      // 상태 알림은 왕복 시간이 바뀔 때마다(2초) 온다. 크기 맞추기는 '열림'으로 바뀐 순간에만 한다.
      // (매번 하면 Claude Code가 2초마다 화면을 다시 그려 틱틱 움직인다)
      let was = ''
      const off = link.onState((st) => {
        if (exited || st.status === was) return
        was = st.status
        setConn(st.status === 'open' ? 'open' : st.status === 'retrying' ? 'retrying' : 'connecting')
        // 숨은 탭이 다시 붙을 때 크기를 보내면 지금 보고 있는 휴대폰의 크기를 빼앗는다(12/5). 보이는 탭만 보낸다.
        if (st.status === 'open') { fit.fit(); sendSize(true) }
      })
      return off
    }
    const reconnect = () => {
      if (closed || exited) return
      setConn('retrying')
      retry++
      timer = window.setTimeout(() => void open(), Math.min(4000, 300 * 2 ** retry))
    }
    const open = async () => {
      setConn(retry ? 'retrying' : 'connecting')
      try {
        const url = await wsURL(token, sessionId)
        if (closed || exited) return
        ws = new WebSocket(url)
      } catch {
        reconnect()
        return
      }
      ws.binaryType = 'arraybuffer'
      let first = true
      ws.onopen = () => {
        retry = 0
        setConn('open')
        fit.fit()
        sendSize()
      }
      ws.onmessage = (e) => {
        if (typeof e.data === 'string') {
          try {
            const m = JSON.parse(e.data)
            if (m.type === 'ctl') onCtl(m.owner, m.you)
            if ((m.type ?? m.t) === 'link' && (m.state === 'online' || m.state === 'offline')) { linkOff = m.state === 'offline'; linkRef.current?.(m.state) }
            if (m.type === 'exited') {
              exited = true
              setConn('exited')
              exitRef.current()
            }
          } catch { /* 무시 */ }
          return
        }
        if (first) {
          unpin()
          term.reset() // 다시 붙을 때는 서버가 보내는 최근 출력으로 새로 그린다.
          first = false
          writeOut(new Uint8Array(e.data), true) // 첫 묶음 = 서버의 최근 출력 전체(server/main.go readFrom)
          return
        }
        term.write(new Uint8Array(e.data))
      }
      ws.onclose = reconnect
    }

    // 조작권: 한 셸을 여러 기기가 같이 볼 때 크기와 입력은 조작하는 기기 하나만(server/control.go).
    // 조작권을 받는 순간 내 크기로 다시 그리게 하고, 잃으면 입력을 멈춘다. 가져오기는 '여기에서 조작하기'로만.
    let you: boolean | null = null
    function onCtl(owner: string, mine: boolean) {
      const was = you
      you = mine
      setControl({ owner, you: mine })
      if (mine && was !== true) { fit.fit(); sendSize(true) }
      if (!mine) term.blur()
    }
    takeRef.current = () => {
      fit.fit()
      if (rtc) rtc.take(term.cols, term.rows)
      else if (ws?.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ type: 'take', cols: term.cols, rows: term.rows }))
      term.focus()
    }
    const sendRaw = (d: string) => {
      if (you === false) return // 다른 기기가 조작 중(서버도 버린다)
      if (linkOff) return // 다른 Mac 연결 끊김: 다시 붙은 뒤 엉뚱한 입력이 가지 않게(설계 7절)
      if (rtc) rtc.input(d)
      else if (ws?.readyState === WebSocket.OPEN) ws.send(enc.encode(d))
    }
    // 한글 바꿔치기(Q2 3차, imeReplace.ts): 셸로 나가는 xterm 데이터를 보아 「우리가 보낸 뒤 커서가 안 움직인 글자」를 기억한다
    const repl = new ReplaceTracker()
    let keySent = '' // 이번 keydown 뒤 xterm이 보낸 것(IME 없는 ä는 xterm이 keypress에서 보내고 브라우저가 같은 글자로 insertText도 준다)
    const input = (d: string) => {
      if (decideRef.current && d !== '\x1b' && d !== '\x03') { flash(t('gate.decideInputBlocked'), true); return }
      repl.sent(d); keySent += d; sendRaw(d)
    }
    const dataSub = term.onData(input)
    // 파일을 ⌘V로 붙이거나 끌어다 놓으면 올리고 따옴표 경로를 입력 줄에(termDrop.ts, W41 ③)
    let upTimer = 0
    const flash = (text: string, err = false) => { setUp({ text, err }); window.clearTimeout(upTimer); upTimer = window.setTimeout(() => setUp(null), err ? 6000 : 2500) }
    // 모은 것을 올리고 경로 한 줄을 입력 줄에. 폴더는 묶음 하나(끌어 놓을 때마다 새 id)에 rel로, 입력 줄에는 폴더 자리 하나
    const attach = async (d: Dropped) => {
      if (you === false) return // 다른 기기가 조작 중
      const inGroup = d.folders.flatMap((f) => f.files)
      if (inGroup.length && overGroupLimit(inGroup.map((x) => x.file.size))) { flash(t('terminal.attachTooMany'), true); return }
      const total = d.loose.length + inGroup.length
      if (total === 0) { flash(t('terminal.attachEmpty'), true); return }
      let done = 0
      const tick = () => setUp({ text: t('terminal.attaching', { done, n: total }) })
      window.clearTimeout(upTimer)
      tick()
      try {
        const group = inGroup.length ? newGroup() : ''
        const one = async (f: File, rel?: string) => {
          const r = await api.uploadFull(token, f, f.name, rel ? { group, rel } : undefined)
          done++
          if (!closed) tick()
          return r
        }
        const loose = await pool(d.loose, 4, (f) => one(f))
        const grouped = await pool(inGroup, 4, (x) => one(x.file, x.rel))
        if (closed) return
        const gp = grouped.find((r) => r.groupPath)?.groupPath
        let paths = [...loose.map((r) => r.path ?? ''), ...(gp ? d.folders.map((f) => folderPath(gp, f.name)) : grouped.map((r) => r.path ?? ''))]
        if (remote) {
          try {
            // ③: 낱개는 올린 id, 폴더는 묶음 id 하나(맨 위 조각마다 경로 하나가 온다)
            const r = await remoteApi.attach(token, sessionId, loose.map((x) => x.id).filter(Boolean), group ? [group] : [])
            paths = r.paths ?? []
          } catch (err) { if (!closed) flash(attachErrText(err), true); return }
          if (closed) return
        }
        term.paste(sanitizePaste(pathLine(paths))) // 괄호 붙여넣기라 Enter로 보내지지 않는다. 파일 이름의 제어 문자도 지운다(pasteSafe)
        term.focus()
        flash(t('terminal.attached', { n: paths.filter(Boolean).length }))
      } catch (err) {
        flash((err as Error).message, true) // 서버 문장(한도·경로·같은 이름)
      }
    }
    // 메뉴바 앱의 Finder 복사. 이 Mac의 터미널에서만 원래 경로를 사용한다.
    const pasteTarget = term.textarea
    const onFinderPaste = (event: Event) => {
      if (closed || remote || splitRemote(sessionId) || document.activeElement !== pasteTarget) return
      const paths: unknown = (event as CustomEvent).detail
      if (!Array.isArray(paths) || !paths.length || !paths.every(p => typeof p === 'string' && p.startsWith('/'))) return
      event.preventDefault()
      if (you === false) return
      if (paths.some(p => sanitizePaste(p) !== p || /[\r\n\t]/.test(p))) {
        flash(t('terminal.pasteDenied'), true)
        return
      }
      term.paste(pathLine(paths))
    }
    pasteTarget?.addEventListener('rpFinderPaste', onFinderPaste)
    const onPaste = (e: ClipboardEvent) => {
      const data = e.clipboardData
      const raw = Array.from(data?.files ?? [])
      if (!raw.length && !data?.getData('text/uri-list')) {
        const image = Array.from(data?.items ?? []).find(item => item.kind === 'file' && item.type.startsWith('image/'))
        const file = image?.getAsFile()
        if (file) raw.push(file)
      }
      const files = pickFiles(raw, 'paste').map(file => file.name ? file :
        new File([file], file.type === 'image/tiff' ? 'screenshot.tiff' : 'screenshot.png', { type: file.type }))
      if (!files.length) {
        // 글 붙여넣기: 제어 문자(ESC·C1 등)가 있을 때만 가로채 지운 글로 붙인다 — 붙여넣기 끝 표시로 감싸기를 빠져나가 명령이 실행되지 않게(pasteSafe).
        // 깨끗한 글은 지금처럼 xterm이 받는다
        const text = e.clipboardData?.getData('text/plain') ?? ''
        const clean = sanitizePaste(text)
        if (clean !== text) { e.preventDefault(); e.stopPropagation(); if (clean) term.paste(clean) }
        return
      }
      e.preventDefault(); e.stopPropagation()
      void attach({ loose: files, folders: [] })
    }
    const onDragOver = (e: DragEvent) => { if (e.dataTransfer?.types.includes('Files')) { e.preventDefault(); e.dataTransfer.dropEffect = 'copy' } }
    const onDrop = (e: DragEvent) => {
      const dt = e.dataTransfer
      if (!dt?.types.includes('Files')) return
      e.preventDefault(); e.stopPropagation()
      void collectDrop(dt).then(attach, (err) => flash((err as Error).message, true))
    }
    el.addEventListener('paste', onPaste, true) // xterm보다 먼저(캡처)
    el.addEventListener('dragover', onDragOver)
    el.addEventListener('drop', onDrop)
    // 화면 색을 먼저 입히고, 셸 세션이면 고른 테마를 불러와 덮는다(칸 바탕도 같이)
    const box = el.parentElement
    let painted = 0
    const onTheme = () => {
      const n = ++painted
      term.options.theme = themeNow()
      box?.style.removeProperty('--term-bg')
      const agents = themeAgents()
      if (agents) void syncClaudeTheme(resolvedTheme(), (on, th) => api.setTermPref(token, on, th)).catch(() => {}) // 화면 모드가 바뀌면 새 Claude 세션 테마도
      if (!shell && !agents) return
      void shellTheme(resolvedTheme()).then((th) => {
        if (!th || n !== painted) return
        term.options.theme = th
        box?.style.setProperty('--term-bg', th.background)
      })
    }
    onTheme()
    const onFont = () => { term.options.fontSize = termFont(); fit.fit(); sendSize() }
    window.addEventListener('rp-theme', onTheme)
    window.addEventListener('rp-shelltheme', onTheme)
    window.addEventListener('rp-termfont', onFont)
    if (ctl) ctl.current = {
      key: (k) => {
        const arrow = { up: 'A', down: 'B', right: 'C', left: 'D' } as Record<string, string>
        if (arrow[k]) input((term.modes.applicationCursorKeysMode ? '\x1bO' : '\x1b[') + arrow[k])
        else input({ esc: '\x1b', tab: '\t', enter: '\r', ctrlc: '\x03' }[k as 'esc'])
      },
      focus: () => term.focus(),
      // 「붙여넣기」 단추(1.2.0, DESIGN 「휴대폰 위쪽 줄과 보조 키」 ②): 누른 그 자리에서 클립보드를 읽어(사용자 동작 안이라 허락 창이 뜰 수 있음)
      // 터미널 붙여넣기와 같은 길(term.paste = 괄호 붙여넣기)로, 제어 문자는 지우고(pasteSafe) 보낸다
      paste: async () => {
        try {
          const board = navigator.clipboard
          let text = ''
          if (board?.read) {
            const items = await board.read()
            if (closed) return
            const item = items.find(x => x.types.includes('text/plain'))
            if (item) text = await (await item.getType('text/plain')).text()
            if (!text) {
              const image = items.find(x => x.types.includes('image/png') && !x.types.includes('text/uri-list'))
              if (image) {
                const blob = await image.getType('image/png')
                if (!closed) await attach({ loose: [new File([blob], 'screenshot.png', { type: 'image/png' })], folders: [] })
                return
              }
            }
          } else if (board?.readText) text = await board.readText()
          else { flash(t('terminal.pasteDenied'), true); return }
          if (closed) return
          const clean = sanitizePaste(text)
          if (!clean) { flash(t('terminal.pasteEmpty'), true); return }
          term.paste(clean)
        } catch { if (!closed) flash(t('terminal.pasteDenied'), true) }
      },
      // 휴대폰은 xterm에서 손가락으로 글자를 고를 수 없어서, 화면 글을 그대로 꺼내 복사 창에 보여 준다.
      text: () => {
        const b = term.buffer.active
        const out: string[] = []
        for (let i = 0; i < b.length; i++) {
          const ln = b.getLine(i)
          if (!ln) continue
          const s = ln.translateToString(true)
          if (ln.isWrapped && out.length) out[out.length - 1] += s
          else out.push(s)
        }
        while (out.length && !out[out.length - 1].trim()) out.pop()
        return out.join('\n')
      },
    }
    const untype = touchInput(term, el, input) // 휴대폰 한글 입력은 입력칸 변화로 보낸다
    // Shift+Enter는 줄바꿈: xterm은 그냥 Enter(\r)로 보내므로 ESC+Enter로 바꾼다.
    // Claude Code·Codex는 이를 줄바꿈으로, zsh는 줄 안에 새 줄 넣기로 받는다.
    // Mac ⌘ 단축키(iTerm '자연스러운 텍스트 편집'과 같게): ⌘←/→ 줄 처음·끝(Ctrl+A/E — zsh·bash·Claude Code·Codex 모두 알아듣는다.
    // Home 신호는 macOS 기본 zsh가 묶어 두지 않아 안 먹는다), ⌘⌫ 줄 앞쪽 지우기(Ctrl+U), ⌘↑/↓ 맨 위·맨 아래로 스크롤.
    const cmdKeys: Record<string, () => void> = {
      ArrowLeft: () => input('\x01'),
      ArrowRight: () => input('\x05'),
      Backspace: () => input('\x15'),
      ArrowUp: () => term.scrollToTop(),
      ArrowDown: () => term.scrollToBottom(),
    }
    // 고르면 바로 복사(iTerm·Ghostty와 같게). 데스크톱만: 휴대폰은 복사 창을 쓴다.
    const fine = !matchMedia('(pointer: coarse)').matches
    let copiedTimer = 0
    const copyText = (s: string, msg = t('terminal.copied')) => {
      if (!s || !navigator.clipboard) return
      void navigator.clipboard.writeText(s).then(() => {
        if (closed) return
        setCopied(msg) // 셸 아래쪽에 "클립보드로 복사 완료"를 잠깐 띄운다
        window.clearTimeout(copiedTimer)
        copiedTimer = window.setTimeout(() => setCopied(null), 1600)
      }, () => {})
    }
    const copySel = () => copyText(term.getSelection())
    // W60: 클립보드는 사용자가 이 터미널에서 실제로 고를 때만 쓴다. 클릭만 해도(포커스 주기) 남아 있던 예전 선택을 다시 복사해
    // 다른 곳에서 복사한 값을 덮어쓰던 것을 막는다: 누르는 동안 선택이 바뀌었을 때만 mouseup에서 복사
    let selMoved = false
    let lastAct = 0 // 이 터미널에서 마지막으로 마우스를 떼거나 키를 누른 시각(OSC 52 받기 판단)
    const onMouseDown = () => { selMoved = false }
    const onMouseUp = () => {
      lastAct = Date.now()
      if (fine) setTimeout(() => { if (selMoved && term.hasSelection()) copySel(); selMoved = false }, 0)
    }
    const onKeyAct = () => { lastAct = Date.now() }
    el.addEventListener('mousedown', onMouseDown, true)
    el.addEventListener('mouseup', onMouseUp)
    el.addEventListener('keydown', onKeyAct, true)
    // OSC 52(앱이 클립보드에 넣어 달라는 신호): Claude Code 전체화면 모드는 마우스를 직접 받아
    // 자기 화면에서 고르고, 고른 글을 이 신호로 보낸다. xterm은 기본으로 무시해서 드래그 복사가 안 됐다.
    // 쓰기만 받고, 클립보드 읽기 요청('?')은 거절한다(세션이 사용자의 클립보드를 읽지 못하게).
    // W60: 세션 화면을 열면 서버가 최근 출력을 다시 보내는데, 거기 섞인 예전 OSC 52가 클립보드를 덮어썼다(Claude 세션에서만).
    // 그래서 사용자가 이 터미널에서 방금(1.5초 안) 마우스를 떼거나 키를 눌렀을 때만 받는다(Claude Code는 고른 직후에 보낸다)
    const osc52 = term.parser.registerOscHandler(52, (data) => {
      const b64 = data.slice(data.indexOf(';') + 1)
      if (!b64 || b64 === '?') return true
      if (inReplay() || Date.now() - lastAct > 1500 || document.visibilityState !== 'visible') return true
      try {
        const bin = atob(b64)
        copyText(new TextDecoder().decode(Uint8Array.from(bin, (c) => c.charCodeAt(0))))
      } catch { /* 깨진 신호는 무시 */ }
      return true
    })
    // ⌘⇧←/→: 커서에서 줄 처음·끝까지 고르기(여러 줄로 접힌 긴 명령은 한 줄로 본다), ⌘⇧↑/↓: 커서에서 맨 위·맨 아래까지.
    // 고른 뒤 지우기(⌫·Delete)나 글자를 치면 macOS 글 편집처럼 고른 부분을 지운다(줄 앞은 Ctrl+U, 줄 뒤는 Ctrl+K).
    let kbSel: 'head' | 'tail' | null = null
    let selecting = false
    const selSub = term.onSelectionChange(() => { selMoved = true; if (!selecting) kbSel = null })
    const select = (col: number, row: number, len: number, kind: typeof kbSel) => {
      if (len <= 0) return
      selecting = true
      term.select(col, row, len)
      selecting = false
      kbSel = kind
      copySel()
    }
    const selKeys: Record<string, () => void> = {
      ArrowLeft: () => {
        const b = term.buffer.active, row = b.baseY + b.cursorY
        let top = row
        while (top > 0 && b.getLine(top)?.isWrapped) top--
        select(0, top, (row - top) * term.cols + b.cursorX, 'head')
      },
      ArrowRight: () => {
        const b = term.buffer.active, row = b.baseY + b.cursorY
        let end = row
        while (b.getLine(end + 1)?.isWrapped) end++
        const endCol = b.getLine(end)?.translateToString(true).length ?? 0
        select(b.cursorX, row, (end - row) * term.cols + endCol - b.cursorX, 'tail')
      },
      ArrowUp: () => {
        const b = term.buffer.active
        select(0, 0, (b.baseY + b.cursorY) * term.cols + b.cursorX, null)
      },
      ArrowDown: () => {
        const b = term.buffer.active, row = b.baseY + b.cursorY
        select(b.cursorX, row, (b.length - 1 - row) * term.cols + term.cols - b.cursorX, null)
      },
    }
    const keyHandler = (e: KeyboardEvent): boolean => {
      // 한글 자모 풀림(Q2, 1.1.1): WebKit(Safari·앱 창)은 IME 글자 keydown을 229가 아니라 실제 키 번호(ㅎ=71)로 줄 때가 있다.
      // 그러면 xterm이 자모를 그대로 보내고 preventDefault까지 해 IME가 조합하지 못한다. 수정키 없는 ASCII 밖 한 글자의
      // keydown은 xterm이 건드리지 않게 둔다 → IME가 있으면 조합 뒤 compositionend로, 없으면(독일어 ä 등) keypress로 xterm이 보낸다
      if (e.type === 'keydown' && e.keyCode !== 229 && !e.ctrlKey && !e.metaKey && !e.altKey && [...e.key].length === 1 && e.key.codePointAt(0)! > 0x7f) return false
      // Q2 3차: 조합 밖의 229 keydown은 xterm에 넘기지 않는다. xterm은 이때 입력칸 값을 기억했다가 setTimeout 뒤 비교해 보내는데,
      // 그 사이 바꿔치기가 오면 입력칸 전체를 다시 보낸다. 조합 없는 글자는 아래 input 처리(insertText·insertReplacementText)가 보낸다
      if (e.type === 'keydown' && e.keyCode === 229 && !e.isComposing && !composing) return false
      if (e.isComposing) return true
      // 선택은 브라우저의 copy 이벤트로 복사한다(WebView 편집 메뉴도 같은 길).
      // Codex에서만 선택 없는 ⌘C를 중단 키로 쓴다. Claude의 자체 선택(OSC 52)은 xterm에 보이지 않는다.
      if (e.metaKey && !e.ctrlKey && !e.altKey && !e.shiftKey && e.key.toLowerCase() === 'c') {
        if (codex && !decideRef.current && !term.hasSelection() && e.type === 'keydown') { e.preventDefault(); input('\x03') }
        return false
      }
      if (e.metaKey && e.shiftKey && !e.ctrlKey && !e.altKey && selKeys[e.key]) {
        if (e.type === 'keydown') { e.preventDefault(); selKeys[e.key]() }
        return false
      }
      // 키보드로 고른 줄 앞·뒤를 지우기·덮어 쓰기
      if (kbSel && e.type === 'keydown' && !e.metaKey && !e.ctrlKey && !e.altKey && term.hasSelection()) {
        const kill = kbSel === 'head' ? '\x15' : '\x0b'
        if (e.key === 'Backspace' || e.key === 'Delete') {
          e.preventDefault(); kbSel = null; term.clearSelection(); input(kill)
          return false
        }
        if (e.key.length === 1) { kbSel = null; term.clearSelection(); input(kill) } // 글자는 지운 뒤 xterm이 그대로 보낸다
      }
      if (e.metaKey && !e.ctrlKey && !e.altKey && !e.shiftKey && cmdKeys[e.key]) {
        if (e.type === 'keydown') { e.preventDefault(); cmdKeys[e.key]() }
        return false
      }
      if (e.key !== 'Enter' || !e.shiftKey || e.metaKey || e.ctrlKey || e.altKey) return true
      if (e.type === 'keydown') { e.preventDefault(); input('\x1b\r') }
      return false
    }
    term.attachCustomKeyEventHandler(klog ? (e) => klog.handler(e, keyHandler(e)) : keyHandler)
    // 한글 조합 중에는 크기를 바꾸지 않는다(휴대폰 자판의 추천 줄이 나타났다 사라지며 높이가 바뀌면
    // 셸이 다시 그려져 조합 중인 글자가 끊긴다). 조합이 끝나면 한 번 맞춘다.
    let composing = false, resizeLater = false
    const ta = term.textarea
    const onCompStart = () => { composing = true }
    const onCompEnd = () => { composing = false; if (resizeLater) { resizeLater = false; fit.fit(); layoutSize() } }
    ta?.addEventListener('compositionstart', onCompStart)
    ta?.addEventListener('compositionend', onCompEnd)
    // 바꿔치기(위 tail 설명): 입력칸 위 요소에서 capture로 먼저 받는다(휴대폰은 touchInput이 먼저 가로채 여기까지 오지 않는다)
    let before = ''
    const onBeforeInput = (e: Event) => {
      if (e.target !== ta) return
      const ie = e as InputEvent
      if (ie.inputType === 'insertReplacementText') before = ta!.value
    }
    const onTextInput = (e: Event) => {
      if (e.target !== ta) return
      const ie = e as InputEvent
      // 조합 없는 insertText(새 음절 첫 자모, IME 켠 채 친 숫자·문장부호 등)는 우리가 보낸다(xterm에 넘기지 않아 두 번 나가지 않음)
      if (ie.inputType === 'insertText' && !ie.isComposing && ie.data && !composing) {
        e.stopImmediatePropagation()
        if (keySent === ie.data) { keySent = ''; return } // 같은 키에서 xterm이 이미 보냄(keypress 길)
        repl.inserted(ie.data); input(ie.data); return
      }
      if (ie.inputType !== 'insertReplacementText') return
      e.stopImmediatePropagation() // xterm은 이 입력을 쓰지 않는다
      const out = repl.replaced(before, ta!.value)
      if (out && decideRef.current) { flash(t('gate.decideInputBlocked'), true); return } // 결정 대기 중(검토 nit)
      if (out) sendRaw(out)
    }
    const onKeyFresh = (e: KeyboardEvent) => { if (e.target === ta) keySent = '' }
    el.addEventListener('keydown', onKeyFresh, true)
    el.addEventListener('beforeinput', onBeforeInput, true)
    el.addEventListener('input', onTextInput, true)
    // 화면 틀이 바뀌어 생긴 크기(termSize.ts): 손가락 화면은 줄 수만 바뀐 것을 읽는 중엔 미루고 맨 아래면 묶어 보낸다(12/12 안드로이드)
    // 읽던 자리를 기다리는 동안(pin, 아래 ED3)은 맨 아래가 아니다(ED3 직후 viewportY·baseY가 0이라 맨 아래처럼 보인다)
    const atBottom = () => !pin && atBufferBottom(term.buffer.active)
    function layoutSize() {
      const act = sizeAct({ coarse: matchMedia('(pointer: coarse)').matches, cols: term.cols, rows: term.rows, sentCols, sentRows, atBottom: atBottom() })
      if (act === 'now') sendSize()
      else if (act === 'skip') { sizeHeld = false; window.clearTimeout(sizeSoon) } // 미뤄 둔 사이 보낸 크기로 돌아옴: 보낼 것 없음
      else if (act === 'hold') { sizeHeld = true; window.clearTimeout(sizeSoon) }
      else if (act === 'soon') {
        window.clearTimeout(sizeSoon)
        sizeSoon = window.setTimeout(() => { if (closed) return; if (atBottom()) sendSize(); else sizeHeld = true }, SIZE_SOON_MS)
      }
    }
    const ro = new ResizeObserver(() => {
      if (composing) { resizeLater = true; return }
      fit.fit()
      layoutSize()
    })
    ro.observe(el)
    // 휴대폰 자판이 올라오는 순간(W36 사용자 보고): 터미널을 커서 줄(맨 아래)로, iOS가 위로 밀어 올린 문서 스크롤도 되돌린다.
    // 자판이 올라오는 순간 한 번만, 그리고 사용자가 위로 스크롤해 읽던 중이 아니었을 때만(그때는 끌어내리지 않는다)
    // 자판 열림 판단은 viewport.ts(W38). 열리는 순간 맨 아래였는지 재고, 앱 높이가 줄어 fit이 끝난 뒤 맞춘다
    let wasBottom = true
    const offKb = onKeyboard((on) => {
      if (!on || document.activeElement !== ta) return
      requestAnimationFrame(() => requestAnimationFrame(() => {
        if (closed) return
        if (wasBottom && !pin) term.scrollToBottom()
        if (window.scrollY !== 0) window.scrollTo(0, 0)
      }))
    })
    // 맨 아래에 있었는지는 늘 기억해 둔다(자판이 뜨며 크기가 바뀌기 전 값이 필요하다)
    // 미뤄 둔 크기는 맨 아래로 돌아오면 보낸다(그때 TUI가 다시 그려도 읽던 자리가 없다)
    const scrollSub = term.onScroll(() => { wasBottom = atBottom(); if (sizeHeld && wasBottom) sendSize() })
    // 위로 올려 읽는 동안 TUI가 스크롤백을 지우고(ED3) 대화 전체를 다시 써도 읽던 자리를 지킨다(12/13 사용자 보고, scrollPin.ts).
    // xterm은 ED3에서 보던 위치를 버린다. 지우기 전에 보던 줄을 기억하고, 다시 쓰인 출력에서 같은 글을 찾아 돌려놓는다
    const ed3 = term.parser.registerCsiHandler({ final: 'J' }, (p) => {
      if (p[0] !== 3 || pin || term.buffer.active.type !== 'normal' || atBottom()) return false
      const b = term.buffer.active
      pin = pinAt((i) => b.getLine(i)?.translateToString(true), b.viewportY)
      const mine = pin
      const oldBase = b.baseY
      const restore = () => {
        if (closed || pin !== mine) return
        const nb = term.buffer.active
        if (nb.type !== 'normal') return
        unpin()
        const at = findPin((i) => nb.getLine(i)?.translateToString(true), mine, nb.baseY)
        term.scrollToLine(at?.y ?? pinFallback(mine.y, oldBase, nb.baseY))
      }
      cancelDeadline = pinDeadline(term, restore)
      return false // 지우기는 xterm이 그대로 한다
    })
    // 사용자가 직접 스크롤하거나(스크롤바 끌기·누르기는 pointerdown) 키를 누르면(xterm이 맨 아래로 감) 기다리던 자리는 버린다
    // Codex가 마우스 추적을 켜면 xterm은 휠을 앱으로만 보낸다.
    // 일반 화면은 기록을 직접 읽고, 기록이 없는 화면은 Page Up/Down 입력을 쓴다.
    let wheelRest = 0, wheelAt = -Infinity, pageAt = -Infinity
    let wheelMode = ''
    const onWheel = (e: WheelEvent) => {
      unpin()
      // touchScroll이 만든 합성 휠과 수정키 조합은 기존 경로를 유지한다.
      if (!codex || !e.isTrusted || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey ||
        !e.deltaY || Math.abs(e.deltaX) > Math.abs(e.deltaY)) return
      const b = term.buffer.active
      const local = b.type === 'normal' && b.baseY > 0
      if (local && term.modes.mouseTrackingMode === 'none') return // xterm 기본 스크롤
      e.preventDefault()
      e.stopPropagation()
      const dir = Math.sign(e.deltaY)
      const mode = (local ? 'lines' : 'page') + dir
      const now = performance.now()
      if (mode !== wheelMode || now - wheelAt > 200) { wheelRest = 0; pageAt = -Infinity }
      wheelAt = now
      wheelMode = mode
      const height = Math.max(1, el.clientHeight / term.rows)
      const delta = e.deltaMode === 2 ? e.deltaY * term.rows : e.deltaMode === 1 ? e.deltaY : e.deltaY / height
      wheelRest += delta
      if (local) {
        const lines = Math.trunc(wheelRest)
        if (lines) { wheelRest -= lines; term.scrollLines(lines) }
      } else if (Math.abs(wheelRest) >= 1 && (e.deltaMode !== 0 || Math.abs(e.deltaY) >= 80 || now - pageAt >= 160)) {
        // 작은 관성 입력만 제한한다. 휠 눈금이 연달아 와도 한 번씩 넘긴다.
        wheelRest = 0
        pageAt = now
        if (!decideRef.current && !exited && !closed) input(dir < 0 ? '\x1b[5~' : '\x1b[6~')
      }
    }
    el.addEventListener('wheel', onWheel, { capture: true, passive: false })
    el.addEventListener('pointerdown', unpin, true)
    el.addEventListener('touchstart', unpin, true)
    el.addEventListener('keydown', unpin, true)
    const writeSub = term.onWriteParsed(() => {
      setMouseTracking(codex && term.modes.mouseTrackingMode !== 'none')
      const b = term.buffer.active
      // 대체 화면에는 일반 화면의 줄이 없다. 돌아온 뒤에만 복원한다.
      if (pin && b.type !== 'normal') return
      if (pin) {
        const at = findPin((i) => b.getLine(i)?.translateToString(true), pin, b.baseY)
        if (at) { if (at.sure) unpin(); if (b.viewportY !== at.y) term.scrollToLine(at.y) }
        return
      }
      wasBottom = atBufferBottom(b)
    })
    const offState = token === RTC ? openRTC() : (void open(), null)

    return () => {
      closed = true
      window.clearTimeout(timer)
      window.clearTimeout(sizeSoon)
      ro.disconnect()
      offKb()
      scrollSub.dispose()
      pathLinks.dispose()
      sessLinks.dispose()
      writeSub.dispose()
      unpin()
      ed3.dispose()
      el.removeEventListener('wheel', onWheel, true)
      el.removeEventListener('pointerdown', unpin, true)
      el.removeEventListener('touchstart', unpin, true)
      el.removeEventListener('keydown', unpin, true)
      ta?.removeEventListener('compositionstart', onCompStart)
      ta?.removeEventListener('compositionend', onCompEnd)
      untouch()
      klogData?.dispose()
      el.removeEventListener('keydown', onKeyFresh, true)
      el.removeEventListener('beforeinput', onBeforeInput, true)
      el.removeEventListener('input', onTextInput, true)
      klog?.dispose()
      el.removeEventListener('mouseup', onMouseUp)
      el.removeEventListener('mousedown', onMouseDown, true)
      el.removeEventListener('keydown', onKeyAct, true)
      window.clearTimeout(copiedTimer)
      selSub.dispose()
      osc52.dispose()
      dataSub.dispose()
      pasteTarget?.removeEventListener('rpFinderPaste', onFinderPaste)
      el.removeEventListener('paste', onPaste, true)
      el.removeEventListener('dragover', onDragOver)
      el.removeEventListener('drop', onDrop)
      window.clearTimeout(upTimer)
      window.removeEventListener('rp-theme', onTheme)
      window.removeEventListener('rp-shelltheme', onTheme)
      window.removeEventListener('rp-termfont', onFont)
      if (ctl) ctl.current = null
      untype()
      ws?.close()
      offState?.()
      rtc?.close()
      term.dispose()
    }
  }, [token, sessionId, shell, remote, codex])

  return (
    <div className={`term${mouseTracking ? ' term--mouse' : ''}${control && !control.you ? ' term--away' : ''}`}>
      <div className="term__screen" ref={host} />
      {mouseTracking && <div className="term__select-hint">{t(mac ? 'terminal.selectHintMac' : 'terminal.selectHint')}</div>}
      <div className={`term__copied${copied ? ' term__copied--on' : ''}`} role="status" aria-live="polite">
        {copied ?? ''}
      </div>
      {up && <div className={`term__up${up.err ? ' term__up--err' : ''}`} role="status" aria-live="polite">{up.text}</div>}
      {control && !control.you && conn === 'open' && (
        <div className="term__away" role="status">
          <p>{t('terminal.away', { name: control.owner || t('terminal.otherDevice') })}</p>
          <button className="btn btn--primary" onClick={() => takeRef.current()}>{t('terminal.take')}</button>
        </div>
      )}
      {conn !== 'open' && (
        <div className={`term__state term__state--${conn}`} role="status">
          {conn === 'connecting' ? t('terminal.connecting') : conn === 'retrying' ? t('terminal.reconnecting') : t('terminal.ended')}
        </div>
      )}
    </div>
  )
}
