// 첫 실행 둘러보기(T1, 설계 문서, DESIGN.md 「첫 실행 둘러보기」).
//  - 실제 화면 위 코치 마크 6단계: ① 새 요청 ② 세션 줄 누르기 ③ 세션 줄 오른쪽 클릭 ④ 아래 칸에 나눠 보기 ⑤ 새 창 ⑥ 휴대폰 연결 → 끝 카드.
//    ②③④는 「직접 해 보기」: 실제 동작(tourBus)을 보면 링이 잠깐 초록으로 바뀌고 넘어간다.
//  - 처음 한 번은 스스로 뜬다(끝냄 기록 없음). 1단계는 넘길 수 없고 2단계부터 「나중에 보기」·Esc.
//    나중에 보기 = 이 탭에서는 다시 안 띄우고, 다음에 열 때 그 단계부터.
//  - 시연용 세션은 만들지 않는다: 세션이 없으면 1단계만 짚고 멈췄다가 첫 세션이 생기면 이어서. ④는 세션 2개가 되어야 하고,
//    모자라면 ⑤⑥을 먼저 하고 ④만 남겨 둔다(step SPLIT_LEFT).
//  - 끝냄 기록은 Mac 서버 설정(/api/system/prefs tour, 서버 T1s), 옛 서버면 이 기기 localStorage. 사용 기록은 밖으로 보내지 않는다.
//  - Mac 화면에서만(휴대폰 웹·좁은 화면 X). ?tour=1(메뉴바 「둘러보기 다시 보기」, 설정)이면 기록을 지우고 처음부터.
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type CSSProperties } from 'react'
import { createPortal } from 'react-dom'
import { api } from './live'
import { onTourAct, type TourAct } from './tourBus'
import { openPairWindow } from './appBridge'
import { t, type Key } from './i18n/core'

type Saved = { done: boolean; step: number }
const LOCAL = 'rp.tour'
const LATER = 'rp.tourLater' // 이 탭에서 나중에 보기를 눌렀음(sessionStorage)
/** ④만 남은 상태(세션이 2개가 안 돼 건너뜀). 서버 step은 0~20 */
export const SPLIT_LEFT = 14
const END = 7

/** 주소에 ?tour=1이 있으면 지우고 true(새로 고쳐도 다시 처음부터가 되지 않게) */
function takeTourParam(): boolean {
  const u = new URL(location.href)
  if (u.searchParams.get('tour') !== '1') return false
  u.searchParams.delete('tour')
  history.replaceState(history.state, '', u.pathname + u.search + u.hash)
  return true
}

type Step = {
  title: Key; body: Key
  /** 짚을 곳. 없으면(찾지 못함) 빛 없이 가운데 말풍선 */
  target: () => Element | null
  /** 이 동작을 보면 넘어간다. 없으면 「다음」 단추 */
  act?: TourAct
}
const q = (s: string) => document.querySelector(s)
const row = () => q('.tk.tk--sel[data-key]') ?? q('.tk[data-key]')
const STEPS: Record<number, Step> = {
  1: { title: 'tour.newTitle', body: 'tour.newBody', target: () => q('.bar__new') },
  2: { title: 'tour.openTitle', body: 'tour.openBody', target: () => q('.tk[data-key]'), act: 'open' },
  3: { title: 'tour.menuTitle', body: 'tour.menuBody', target: row, act: 'menu' },
  // 메뉴가 열려 있으면 그 안의 「아래 칸에 띄우기」, 닫혀 있으면 세션 줄(다시 오른쪽 클릭)
  4: { title: 'tour.splitTitle', body: 'tour.splitBody', target: () => q('.amenu [data-key="below"]') ?? row(), act: 'split' },
  5: { title: 'tour.windowTitle', body: 'tour.windowBody', target: () => q('.detail__newwin') },
  6: { title: 'tour.phoneTitle', body: 'tour.phoneBody', target: () => q('.bar__set') },
}

type Box = { x: number; y: number; w: number; h: number; r: number }
const PAD = 6, GAP = 12, BW = 320

export function Tour({ liveToken, sessions, blocked, onWork, onInstall, onWant, endNext }: {
  liveToken: string
  /** 지금 세션 수(셸 포함) */
  sessions: number
  /** 첫 실행 안내(Welcome)처럼 다른 것이 위에 있으면 기다린다 */
  blocked: boolean
  /** 작업 화면으로(대시보드·위키·설정에 있으면 세션 줄이 없다) */
  onWork: () => void
  /** Claude Code·Codex를 찾지 못했을 때 설치 안내 열기 */
  onInstall: () => void
  /** 둘러보기가 뜰 차례인지(T1b): wait = 저장값 읽는 중, on = 뜨려 함(막혀 있어도), off = 끝·나중에·세션 기다림. 첫 실행 안내·안내 띠를 뒤로 미루는 데 쓴다 */
  onWant?: (w: 'wait' | 'on' | 'off') => void
  /** 끝난 뒤 첫 실행 안내 카드가 이어지면 끝 단추를 「시작하기」 대신 「다음」으로(두 번 시작하지 않게, 검토) */
  endNext?: boolean
}) {
  const [again] = useState(takeTourParam)
  const [saved, setSaved] = useState<Saved | null>(null) // null = 아직 읽는 중
  const [server, setServer] = useState(true)
  const [later, setLater] = useState(() => sessionStorage.getItem(LATER) === '1' && !again)
  const [noAgent, setNoAgent] = useState(false)
  const [win, setWin] = useState(false) // 해냈다(초록 링 300ms)

  // 읽기: 서버 설정 tour, 옛 서버면 localStorage. ?tour=1이면 지우고 처음부터
  useEffect(() => {
    let stop = false
    const local = (): Saved | null => { try { return JSON.parse(localStorage.getItem(LOCAL) ?? 'null') } catch { return null } }
    if (again) {
      try { localStorage.removeItem(LOCAL); sessionStorage.removeItem(LATER) } catch { /* 무시 */ }
      api.systemPrefs(liveToken, { tour: null }).then(() => {}, () => { if (!stop) setServer(false) })
      setSaved({ done: false, step: 1 })
      return () => { stop = true }
    }
    api.systemPrefs(liveToken).then(
      (p) => { if (!stop) setSaved(p.tour ?? local() ?? { done: false, step: 1 }) },
      () => { if (!stop) { setServer(false); setSaved(local() ?? { done: false, step: 1 }) } },
    )
    return () => { stop = true }
  }, [liveToken, again])

  const save = useCallback((s: Saved) => {
    setSaved(s)
    try { localStorage.setItem(LOCAL, JSON.stringify(s)) } catch { /* 무시 */ }
    if (server) api.systemPrefs(liveToken, { tour: s }).catch(() => setServer(false))
  }, [liveToken, server])

  // 지금 보일 단계: 세션이 없으면 1단계 뒤에서 멈춤, ④는 세션 2개부터(모자라면 ⑤로 건너뛰고 나중에 ④만)
  let step = saved && !saved.done ? saved.step : 0
  const splitOnly = step === SPLIT_LEFT
  if (splitOnly) step = sessions >= 2 ? 4 : 0
  const waiting = step >= 2 && step < END && sessions === 0
  const show = !!step && !later && !blocked && !waiting
  const want = saved === null ? 'wait' : !!step && !later && !waiting ? 'on' : 'off'
  useEffect(() => { onWant?.(want) }, [want]) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => () => onWant?.('off'), []) // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => { if (show) onWork() }, [show, step]) // eslint-disable-line react-hooks/exhaustive-deps
  // 1단계: Claude Code·Codex가 하나도 없으면 설치 안내로(DESIGN 막히지 않게)
  useEffect(() => {
    if (step !== 1 || !show) return
    api.setup(liveToken).then((s) => setNoAgent(!s.cli?.claude?.found && !s.cli?.codex?.found), () => {})
  }, [step, show, liveToken])

  const skippedSplit = useRef(false)
  const next = useCallback(() => {
    if (!saved) return
    setWin(false)
    if (splitOnly) { save({ done: true, step: END }); return }
    let n = step + 1
    if (n === 4 && sessions < 2) { skippedSplit.current = true; n = 5 }
    if (n >= END) { save(skippedSplit.current ? { done: false, step: SPLIT_LEFT } : { done: false, step: END }); return }
    save({ done: false, step: n })
  }, [saved, step, sessions, splitOnly, save])
  // 끝 카드에서 「시작하기」
  const finish = () => save({ done: true, step: END })
  const postpone = useCallback(() => {
    if (!saved) return
    try { sessionStorage.setItem(LATER, '1') } catch { /* 무시 */ }
    setLater(true)
    save({ done: false, step: splitOnly ? SPLIT_LEFT : step })
  }, [saved, step, splitOnly, save])

  // 직접 해 보기: 그 동작을 보면 초록 링 300ms 뒤 다음
  const cur = step >= 1 && step < END ? STEPS[step] : null
  useEffect(() => {
    if (!show || !cur) return
    return onTourAct((a) => {
      const hit = a === cur.act || (step === 5 && a === 'window') || (step === 6 && a === 'pair')
      if (!hit) return
      setWin(true)
      window.setTimeout(next, matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 300)
    })
  }, [show, cur, step, next])

  // 짚을 곳 따라가기(창 크기·스크롤·메뉴 열림이 바뀌어도)
  const [box, setBox] = useState<Box | null>(null)
  const [el, setEl] = useState<Element | null>(null)
  useEffect(() => {
    if (!show || !cur) { setBox(null); setEl(null); return }
    let raf = 0
    const tick = () => {
      const e = cur.target()
      const r = e?.getBoundingClientRect()
      if (e && r && r.width > 0 && r.height > 0) {
        const rad = Math.max(8, (parseFloat(getComputedStyle(e).borderTopLeftRadius) || 0) + 4)
        // 링(2px)이 화면 밖으로 잘리지 않게 구멍을 화면 안쪽 2px로 당긴다
        const x0 = Math.max(2, r.left - PAD), y0 = Math.max(2, r.top - PAD)
        const x1 = Math.min(window.innerWidth - 2, r.right + PAD), y1 = Math.min(window.innerHeight - 2, r.bottom + PAD)
        const b = { x: x0, y: y0, w: x1 - x0, h: y1 - y0, r: rad }
        setBox((o) => (o && o.x === b.x && o.y === b.y && o.w === b.w && o.h === b.h && o.r === b.r ? o : b))
        setEl((o) => (o === e ? o : e))
      } else { setBox(null); setEl(null) }
      raf = requestAnimationFrame(tick)
    }
    tick()
    return () => cancelAnimationFrame(raf)
  }, [show, cur])

  // 말풍선 자리: 오른쪽 → 아래 → 왼쪽 → 위, 화면 안에 들어가는 곳
  const bub = useRef<HTMLDivElement>(null)
  const head = useRef<HTMLHeadingElement>(null)
  const [bh, setBh] = useState(200)
  useLayoutEffect(() => { if (bub.current) setBh(bub.current.offsetHeight) })
  useEffect(() => { if (show) head.current?.focus() }, [show, step])

  // Esc = 나중에 보기(2단계부터). Tab은 구멍 안 대상과 말풍선 단추만
  useEffect(() => {
    if (!show) return
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && step >= 2) { e.preventDefault(); e.stopPropagation(); postpone(); return }
      if (e.key !== 'Tab' || !bub.current) return
      const sel = 'button:not([disabled]), a[href], [tabindex]:not([tabindex="-1"]), input, [role="menuitem"]'
      const inTarget = el ? [el, ...el.querySelectorAll(sel)].filter((x) => x instanceof HTMLElement && (x.matches(sel) || x.tabIndex >= 0)) as HTMLElement[] : []
      const ring = [...inTarget, ...bub.current.querySelectorAll<HTMLElement>('button')]
      if (!ring.length) return
      const i = ring.indexOf(document.activeElement as HTMLElement)
      e.preventDefault()
      ring[(i + (e.shiftKey ? -1 : 1) + ring.length) % ring.length].focus()
    }
    document.addEventListener('keydown', key, true)
    return () => document.removeEventListener('keydown', key, true)
  }, [show, step, el, postpone])

  if (!show) return null
  const vw = window.innerWidth, vh = window.innerHeight
  const bw = Math.min(BW, vw - 32)
  const end = step >= END
  let pos: CSSProperties = { left: (vw - bw) / 2, top: Math.max(16, (vh - bh) / 2), width: bw }
  let side: 'r' | 'b' | 'l' | 't' | null = null
  if (box && !end) {
    const cy = Math.min(Math.max(16, box.y + box.h / 2 - bh / 2), vh - bh - 16)
    const cx = Math.min(Math.max(16, box.x + box.w / 2 - bw / 2), vw - bw - 16)
    if (box.x + box.w + GAP + bw <= vw - 16) { side = 'r'; pos = { left: box.x + box.w + GAP, top: cy, width: bw } }
    else if (box.y + box.h + GAP + bh <= vh - 16) { side = 'b'; pos = { left: cx, top: box.y + box.h + GAP, width: bw } }
    else if (box.x - GAP - bw >= 16) { side = 'l'; pos = { left: box.x - GAP - bw, top: cy, width: bw } }
    else { side = 't'; pos = { left: cx, top: Math.max(16, box.y - GAP - bh), width: bw } }
  }
  // 꼬리: 대상 가운데를 향해, 말풍선 모서리 안쪽에 머물게
  const tail: CSSProperties | undefined = box && side ? (side === 'r' || side === 'l'
    ? { top: Math.min(Math.max(14, box.y + box.h / 2 - (pos.top as number)), bh - 14) }
    : { left: Math.min(Math.max(14, box.x + box.w / 2 - (pos.left as number)), bw - 14) }) : undefined

  const title = step === 1 && noAgent ? 'tour.noAgentTitle' : cur?.title ?? 'tour.endTitle'
  const body = step === 1 && noAgent ? 'tour.noAgentBody' : cur?.body ?? 'tour.endBody'
  const total = 6
  // body 바로 아래에 그린다(앱 격자·겹침 순서와 상관없이 맨 위)
  return createPortal(
    <div className="tour">
      {/* 막: 구멍 밖은 눌러도 아무 일 없음(닫히지 않음). 구멍 안은 실제 화면이 눌린다 */}
      {box && !end ? (
        <>
          <div className="tour__block" style={{ left: 0, top: 0, width: vw, height: Math.max(0, box.y) }} />
          <div className="tour__block" style={{ left: 0, top: box.y + box.h, width: vw, height: Math.max(0, vh - box.y - box.h) }} />
          <div className="tour__block" style={{ left: 0, top: box.y, width: Math.max(0, box.x), height: box.h }} />
          <div className="tour__block" style={{ left: box.x + box.w, top: box.y, width: Math.max(0, vw - box.x - box.w), height: box.h }} />
          <div className={`tour__hole${win ? ' tour__hole--win' : ''}`} style={{ left: box.x, top: box.y, width: box.w, height: box.h, borderRadius: box.r }} />
        </>
      ) : !end && <div className="tour__block tour__block--dim" style={{ inset: 0 }} />}
      <div ref={bub} key={step} className={`tour__bub${side ? ` tour__bub--${side}` : ''}`} style={pos} role="dialog" aria-modal="true" aria-labelledby="tour-title">
        {side && <span className="tour__tail" style={tail} aria-hidden />}
        {!end && (
          <div className="tour__top">
            <span className="tour__count">{splitOnly ? '' : `${step}/${total}`}</span>
            {step >= 2 && <button type="button" className="tour__later" onClick={postpone}>{t('tour.later')}</button>}
          </div>
        )}
        <h2 className="tour__title" id="tour-title" ref={head} tabIndex={-1}>{t(title)}</h2>
        <p className="tour__body">{t(body)}</p>
        {end ? (
          <div className="tour__btns"><button type="button" className="btn btn--primary btn--sm" onClick={finish}>{t(endNext ? 'tour.next' : 'tour.start')}</button></div>
        ) : step === 1 && noAgent ? (
          <div className="tour__btns">
            <button type="button" className="btn btn--ghost btn--sm" onClick={next}>{t('tour.next')}</button>
            <button type="button" className="btn btn--primary btn--sm" onClick={onInstall}>{t('tour.openInstall')}</button>
          </div>
        ) : step === 6 ? (
          <div className="tour__btns">
            <button type="button" className="btn btn--ghost btn--sm" onClick={next}>{t('tour.noPhone')}</button>
            <button type="button" className="btn btn--primary btn--sm" onClick={() => { openPairWindow(); next() }}>{t('tour.pairNow')}</button>
          </div>
        ) : step === 1 && sessions === 0 ? (
          <p className="tour__try">{t('tour.newWait')}</p>
        ) : cur?.act ? (
          <p className="tour__try">{t('tour.tryIt')}</p>
        ) : (
          <div className="tour__btns"><button type="button" className="btn btn--primary btn--sm" onClick={next}>{t('tour.next')}</button></div>
        )}
      </div>
    </div>,
    document.body,
  )
}
