// Railpunch desktop landing screen.
// Mac 앱 창에서만 ModeAsk 자리를 대신한다(App이 가림). 기차가 들어와 차장이 내려 묻고, 티켓 「객실」·「엔진룸」에 구멍을 뚫어 모드를 고른다.
// 무대는 1200×800 판을 창에 맞춰 비율대로 줄이거나 늘린다. 그림(SVG)은 시안을 그대로 옮겼고, 이 화면만의 표 종이 색·파스텔(landing.css :root --ld-*)은 앱 토큰으로 바꾸지 않는다(어둡게 판 없음).
// 차례(시안 단계 번호): 0 어둠이 걷힘 · 1 기차 진입 · 2 정차(흔들림·김) · 3 문 쪽으로 다가감 · 4 문 열림 · 5 차장 내림 · 6 물러나며 말 걸기 · 7 티켓 · 8 누름 · 9 펀치 · 10 출발
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type CSSProperties } from 'react'
import { t as tr } from './i18n/core'
import type { SummonMode } from './summonRules'
import { LANDING_STEPS, landingFace } from './landingRules'
import lockupUrl from '../../brand/logo/railpunch-lockup.svg?url'
import './landing.css'

const reduceMotion = () => typeof window !== 'undefined' && !!window.matchMedia?.('(prefers-reduced-motion: reduce)').matches

export function Landing({ onPick, replay, onClose }: { onPick: (m: SummonMode) => void; /** 설정 「첫 화면 다시 보기」: 티켓 단계 오른쪽 위 「닫기」 */ replay?: boolean; onClose?: () => void }) {
  const [phase, setPhase] = useState(-1)
  const [picked, setPicked] = useState<SummonMode | null>(null)
  const [fast, setFast] = useState(false)
  // 동작 줄이기(시스템 설정, 바뀌면 따라감): 정지 그림·움직임 없음. 건너뛰기(fast)와 달리 그림도 마지막 장
  const [reduced, setReduced] = useState(reduceMotion)
  const [out, setOut] = useState(false)
  const timers = useRef<number[]>([])
  const later = (ms: number, fn: () => void) => { timers.current.push(window.setTimeout(fn, ms)) }
  const clear = () => { timers.current.forEach(clearTimeout); timers.current = [] }
  // 판 크기 맞춤: 창 전체에 비율대로(남는 곳은 무대 바탕색)
  const [scale, setScale] = useState(1)
  useLayoutEffect(() => {
    const fit = () => setScale(Math.min(window.innerWidth / 1200, window.innerHeight / 800))
    fit()
    window.addEventListener('resize', fit)
    return () => window.removeEventListener('resize', fit)
  }, [])
  // 처음부터 돌리기(처음 열 때·「처음부터 다시 보기」). 동작 줄이기면 단계 7 정지 화면
  const run = useCallback(() => {
    clear(); setPicked(null)
    if (reduceMotion()) { setFast(true); setPhase(7); return }
    setFast(false); setPhase(-1)
    LANDING_STEPS.forEach(([ms, p]) => later(ms, () => setPhase(p)))
  }, [])
  useEffect(() => { run(); return clear }, [run])
  const pickedRef = useRef<SummonMode | null>(null)
  pickedRef.current = picked
  useEffect(() => {
    const mq = window.matchMedia?.('(prefers-reduced-motion: reduce)')
    if (!mq) return
    const f = (e: MediaQueryListEvent) => {
      setReduced(e.matches)
      if (!e.matches) return // 꺼지면 다음 장면부터 움직임(다시 볼 때)
      clear(); setFast(true) // 켜지면 그 자리에서 멈춤: 고르기 전이면 단계 7 + 첫 티켓 초점, 골랐으면 10에서 넘어감
      const m = pickedRef.current
      if (m) { setPhase(10); goNext(m) } else { skipHad.current = true; setPhase(7) }
    }
    mq.addEventListener('change', f)
    return () => mq.removeEventListener('change', f)
  }, [])
  const skip = useCallback(() => { clear(); skipHad.current = true; setFast(true); setPhase(7) }, [])
  // Esc = 건너뛰기(단계 0~6만). 티켓 단계엔 고르지 않고 나가는 길이 없다(다시 보기의 「닫기」 빼고)
  useEffect(() => {
    const f = (e: KeyboardEvent) => { if (e.key === 'Escape' && phase < 7) { e.preventDefault(); skip() } }
    window.addEventListener('keydown', f)
    return () => window.removeEventListener('keydown', f)
  }, [phase, skip])
  // 초점: 처음은 「건너뛰기」, 티켓이 나오면 첫 티켓
  const skipRef = useRef<HTMLButtonElement>(null)
  const firstTk = useRef<HTMLButtonElement>(null)
  // 단계 7이 되었을 때 초점이 「건너뛰기」에 있었을 때만(또는 건너뛰기·동작 줄이기) 첫 티켓으로. 다시 보기(설정)도 처음은 「건너뛰기」
  const skipHad = useRef(false)
  useEffect(() => { if (phase < 7) skipRef.current?.focus({ preventScroll: true }) }, [phase < 7]) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    if (phase !== 7) return
    const a = document.activeElement
    if (skipHad.current || !a || a === document.body) firstTk.current?.focus({ preventScroll: true })
    skipHad.current = false
  }, [phase])
  // 넘어가기: 1000 뒤 낭독 「고른 화면으로 넘어갑니다.」+ 페이드 300 → onPick
  const goNext = (m: SummonMode) => later(1000, () => { setOut(true); later(300, () => onPick(m)) })
  const pick = (m: SummonMode) => {
    if (phase !== 7) return
    clear(); setPicked(m)
    if (fast) { setPhase(10); goNext(m); return } // 동작 줄이기·건너뛴 뒤: 글만 바뀌고 1000 뒤 넘어감
    setPhase(8)
    later(420, () => setPhase(9))
    later(2300, () => { setPhase(10); goNext(m) })
  }
  const who = tr('easy.name')
  const tickets = ([
    { id: 'easy', en: 'CABIN', name: tr('landing.cabin'), lead: tr('landing.cabinLead'), desc: tr('landing.cabinDesc'), shift: 226 },
    { id: 'normal', en: 'ENGINE ROOM', name: tr('landing.engine'), lead: tr('landing.engineLead'), desc: tr('landing.engineDesc'), shift: -226 },
  ] as const).map((d, i) => {
    const shown = phase >= 7, isPicked = picked === d.id, gone = !!picked && !isPicked, punched = isPicked && phase >= 9
    return { ...d, i, isPicked, hidden: !shown || gone,
      style: { transition: 'opacity 320ms cubic-bezier(0.2,0,0,1), transform 420ms cubic-bezier(0.2,0,0,1)', transitionDelay: phase === 7 && !fast ? `${i * 120}ms` : '0ms', opacity: !shown || gone ? 0 : 1,
        transform: !shown ? 'translateY(18px)' : isPicked ? `translateX(${d.shift}px)` : gone ? 'translateY(10px)' : 'none', pointerEvents: phase === 7 ? 'auto' : 'none' } as CSSProperties,
      ring: { background: punched ? 'var(--ld-bg)' : 'transparent', border: punched ? '1.5px solid var(--ld-ink-2)' : '1.5px dashed var(--ld-line-2)', transform: isPicked && phase === 8 ? 'scale(0.82)' : 'scale(1)' } as CSSProperties,
      chip: { transform: punched ? 'translateY(90px)' : 'translateY(0)', opacity: isPicked && phase === 9 ? 1 : 0 } as CSSProperties,
      stub: punched ? tr('landing.punched') : '' }
  })
  const tr2 = (x: string) => (fast || phase < 0 ? 'none' : x)
  const cine = phase < 6
  const ease = 'cubic-bezier(0.16,0.62,0.22,1)'
  const face = landingFace(phase)
  // 장면마다 낭독 한 줄(장면 그림은 aria-hidden): 들어옴 → 물음 → 환영 → 펀치·모심 → 시작·넘어감
  const board = tr(picked === 'easy' ? 'landing.boardEasy' : 'landing.boardNormal'), start = tr(picked === 'easy' ? 'landing.startEasy' : 'landing.startNormal')
  const say = out ? tr('landing.final') : phase >= 10 ? start : phase >= 9 ? tr('landing.sayPunched', { punched: tr('landing.punched'), board }) : phase >= 8 ? tr('landing.welcome') : phase >= 7 ? tr('landing.sayAsk', { ask1: tr('landing.ask1'), ask2: tr('landing.ask2') }) : phase >= 0 ? tr('landing.intro') : '' // 첫 렌더(-1)는 빈 글: live 영역은 바뀜만 읽으므로 60ms 뒤 intro가 읽힘
  const v = {
    line1: phase >= 9 ? tr('landing.welcome') : tr('landing.ask1'),
    line2: phase >= 10 ? tr(picked === 'easy' ? 'landing.startEasy' : 'landing.startNormal') : phase >= 9 ? tr(picked === 'easy' ? 'landing.boardEasy' : 'landing.boardNormal') : tr('landing.ask2'),
    // 표정이 바뀔 때 한 번 재생하는 APNG, 동작 줄이기면 마지막 장 정지 그림(숨쉬기 없음)
    chSrc: `/landing/chajang-${face}-navy@2x.${reduced ? 'png' : 'apng'}`,
    stageH: cine ? '800px' : '464px', trStage: tr2('height 900ms cubic-bezier(0.4,0,0.2,1)'),
    camera: phase >= 3 && phase <= 5 ? 'scale(1.28)' : 'scale(1)', trCamera: tr2('transform 1000ms cubic-bezier(0.4,0,0.2,1)'),
    farMove: phase >= 1 ? 'translateX(0)' : 'translateX(110px)', fgMove: phase >= 1 ? 'translateX(0)' : 'translateX(520px)', fgOpacity: cine ? 1 : 0,
    trPan: phase >= 1 ? tr2(`transform 2600ms ${ease}`) : 'none', trFg: phase >= 1 ? tr2(`transform 2600ms ${ease}, opacity 600ms`) : 'none',
    trainMove: phase >= 1 ? 'translateX(0)' : 'translateX(1600px)', trTrain: phase >= 1 ? tr2(`transform 2600ms ${ease}`) : 'none',
    lean: phase === 1 ? 'skewX(-3deg)' : 'none',
    settleCls: phase === 2 && !fast ? 'settle' : '', shakeCls: phase === 2 && !fast ? 'shake' : '', puffCls: phase === 2 && !fast ? 'puff' : '', linesCls: phase === 1 ? 'lines' : '',
    raysOpacity: phase >= 0 && phase <= 2 ? 1 : 0,
    board: phase >= 2 ? tr('landing.arrived') : tr('landing.soon'), boardColor: phase >= 2 ? '#7fd1a0' : '#f08a7e',
    doorL: phase >= 4 ? 'translateX(-40px)' : 'none', doorR: phase >= 4 ? 'translateX(40px)' : 'none',
    chOpacity: phase >= 5 ? 1 : 0, chMove: phase >= 5 ? 'translateY(0) scale(1)' : 'translateY(-34px) scale(0.86)',
    bubbleOpacity: phase >= 6 ? 1 : 0, bubbleMove: phase >= 6 ? 'translateY(0)' : 'translateY(6px)',
    blackOpacity: phase < 0 ? 1 : 0, trBlack: tr2('opacity 1200ms cubic-bezier(0.4,0,0.2,1)'),
    barTop: cine ? 'translateY(0)' : 'translateY(-100%)', barBot: cine ? 'translateY(0)' : 'translateY(100%)', trBars: tr2('transform 700ms cubic-bezier(0.4,0,0.2,1)'),
  }
  return (
    <div className={`ld${out ? ' ld--out' : ''}`} role="dialog" aria-modal="true" aria-labelledby="ld-title">
    <div className="ld__board" style={{ transform: `translate(-50%, -50%) scale(${scale})` }}>
      <h1 id="ld-title" className="ld__sr">{tr('landing.page')}</h1>
      <div className="ld__sr" role="status" aria-live="polite" aria-atomic="true">{say}</div>
        <div aria-hidden style={{ position: 'relative', flexShrink: '0', overflow: 'hidden', height: v.stageH, transition: v.trStage }}>
          <div style={{ position: 'absolute', left: '0', bottom: '0', width: '1200px', height: '800px' }}>
            <div className={v.shakeCls} style={{ position: 'absolute', inset: '0' }}>
            <div style={{ position: 'absolute', inset: '0', transformOrigin: '575px 640px', transform: v.camera, transition: v.trCamera }}>

              <div style={{ position: 'absolute', inset: '0', transform: v.farMove, transition: v.trPan }}>
                <svg width="1400" height="800" viewBox="0 0 1400 800" aria-hidden style={{ position: 'absolute', left: '-100px', top: '0' }}>
                  <g transform="translate(6 5)" fill="#d8d3c8">
                    <path d="M220 470 V420 A80 80 0 0 1 380 420 V470 Z" /><path d="M460 470 V420 A80 80 0 0 1 620 420 V470 Z" /><path d="M700 470 V420 A80 80 0 0 1 860 420 V470 Z" /><path d="M940 470 V420 A80 80 0 0 1 1100 420 V470 Z" />
                  </g>
                  <g fill="#dde8ee"><path d="M220 470 V420 A80 80 0 0 1 380 420 V470 Z" /><path d="M460 470 V420 A80 80 0 0 1 620 420 V470 Z" /><path d="M700 470 V420 A80 80 0 0 1 860 420 V470 Z" /><path d="M940 470 V420 A80 80 0 0 1 1100 420 V470 Z" /></g>
                  <g fill="none" stroke="#1a1915" strokeWidth="4" strokeLinecap="round" strokeLinejoin="round">
                    <path d="M220 470 V420 A80 80 0 0 1 380 420 V470 Z M300 340 V470 M220 420 H380" />
                    <path d="M460 470 V420 A80 80 0 0 1 620 420 V470 Z M540 340 V470 M460 420 H620" />
                    <path d="M700 470 V420 A80 80 0 0 1 860 420 V470 Z M780 340 V470 M700 420 H860" />
                    <path d="M940 470 V420 A80 80 0 0 1 1100 420 V470 Z M1020 340 V470 M940 420 H1100" />
                    <path d="M0 486 H1400" strokeWidth="3" />
                    <path d="M0 44 H1400" strokeWidth="7" />
                    <path d="M0 196 H1400" strokeWidth="4" />
                    <path d="M0 196 L70 44 L140 196 L210 44 L280 196 L350 44 L420 196 L490 44 L560 196 L630 44 L700 196 L770 44 L840 196 L910 44 L980 196 L1050 44 L1120 196 L1190 44 L1260 196 L1330 44 L1400 196" strokeWidth="3" />
                    <path d="M380 196 V292 M1220 196 V292" />
                  </g>
                  <g fill="#1a1915"><path d="M362 292 H398 L412 318 H348 Z" /><path d="M1202 292 H1238 L1252 318 H1188 Z" /></g>
                  <g fill="#fffefa" stroke="#1a1915" strokeWidth="3"><path d="M366 318 H394 A14 8 0 0 1 366 318 Z" /><path d="M1206 318 H1234 A14 8 0 0 1 1206 318 Z" /></g>
                  <g transform="translate(250 290)">
                    <circle r="36" fill="#d8d3c8" transform="translate(5 4)" />
                    <circle r="36" fill="#fbfaf5" stroke="#1a1915" strokeWidth="4" />
                    <path d="M0 -36 V-28 M36 0 H28 M0 36 V28 M-36 0 H-28" stroke="#1a1915" strokeWidth="3" strokeLinecap="round" />
                    <path d="M0 0 V-22 M0 0 L15 6" stroke="#1a1915" strokeWidth="4" strokeLinecap="round" />
                    <path d="M0 -36 V-94" stroke="#1a1915" strokeWidth="3" />
                  </g>
                </svg>
                <div className="sway" style={{ position: 'absolute', left: '790px', top: '196px', width: '220px', paddingTop: '70px' }}>
                  <div style={{ position: 'absolute', top: '0', left: '36px', height: '70px', borderLeft: '3px solid #1a1915' }}></div>
                  <div style={{ position: 'absolute', top: '0', right: '36px', height: '70px', borderLeft: '3px solid #1a1915' }}></div>
                  <div style={{ background: '#1a1915', borderRadius: '6px', padding: '10px 14px', display: 'flex', alignItems: 'center', gap: '10px', boxShadow: '6px 5px 0 #d8d3c8' }}>
                    <svg width="12" height="17" viewBox="12 4 40 56" aria-hidden><path fillRule="evenodd" d="M19 4H45a7 7 0 0 1 7 7V36a6 6 0 0 0 0 12V53a7 7 0 0 1-7 7H19a7 7 0 0 1-7-7V48a6 6 0 0 0 0-12V11a7 7 0 0 1 7-7zM26 22a6 6 0 1 0 12 0a6 6 0 1 0-12 0z" fill="#efece3" /></svg>
                    <span style={{ color: v.boardColor, fontSize: '15px', fontWeight: '600', transition: 'color 200ms' }}>{v.board}</span>
                    <span className="ld__mono" style={{ color: '#b3ab98', fontSize: '12px', marginLeft: 'auto' }}>RP 01</span>
                  </div>
                </div>
              </div>

              <div style={{ position: 'absolute', left: '150px', top: '488px', width: '880px', height: '280px', transform: v.trainMove, transition: v.trTrain }}>
                <div className={v.settleCls} style={{ position: 'absolute', inset: '0', transformOrigin: '50% 100%', transform: v.lean, transition: 'transform 260ms cubic-bezier(0.2,0,0,1)' }}>
                  <div className={v.linesCls} style={{ position: 'absolute', left: '900px', top: '40px', width: '420px', height: '200px', opacity: '0' }}>
                    <svg width="420" height="200" viewBox="0 0 420 200" aria-hidden><g stroke="#1a1915" strokeWidth="4" strokeLinecap="round"><path d="M10 26 H250" /><path d="M60 70 H400" /><path d="M0 112 H180" /><path d="M90 150 H330" /><path d="M30 188 H140" /></g></svg>
                  </div>
                  <svg width="880" height="280" viewBox="0 0 880 280" aria-hidden style={{ position: 'absolute', inset: '0', overflow: 'visible' }}>
                    <g opacity={v.raysOpacity} stroke="#1a1915" strokeWidth="4" strokeLinecap="round" style={{ transition: 'opacity 500ms' }}><path d="M20 150 H-34" /><path d="M22 138 L-24 116" /><path d="M22 162 L-24 184" /></g>
                    <path d="M96 46 H852 Q872 46 872 66 V248 H24 V170 Q24 120 44 92 L62 66 Q76 46 96 46 Z" fill="#fbfaf5" />
                    <path transform="translate(6 5)" d="M96 46 H852 Q872 46 872 66 V248 H24 V170 Q24 120 44 92 L62 66 Q76 46 96 46 Z" fill="#f4c39a" />
                    <path d="M872 70 l10 10 l-10 10 l10 10 l-10 10 l10 10 l-10 10 l10 10 l-10 10 l10 10 l-10 10 l10 10 l-10 10 l10 10 l-10 10" fill="none" stroke="#1a1915" strokeWidth="3" strokeLinejoin="round" />
                    <rect x="150" y="234" width="160" height="30" rx="6" fill="#1a1915" /><rect x="590" y="234" width="160" height="30" rx="6" fill="#1a1915" />
                    <g fill="#1a1915"><circle cx="186" cy="262" r="15" /><circle cx="274" cy="262" r="15" /><circle cx="626" cy="262" r="15" /><circle cx="714" cy="262" r="15" /></g>
                    <g fill="#efece3"><circle cx="186" cy="262" r="5" /><circle cx="274" cy="262" r="5" /><circle cx="626" cy="262" r="5" /><circle cx="714" cy="262" r="5" /></g>
                    <path d="M96 46 H852 Q872 46 872 66 V236 H24 V170 Q24 120 44 92 L62 66 Q76 46 96 46 Z" fill="none" stroke="#1a1915" strokeWidth="5" strokeLinejoin="round" />
                    <path d="M24 236 H872 V248 H24 Z" fill="#1a1915" />
                    <path d="M100 28 H846 Q864 28 864 46 H76 Q80 28 100 28 Z" fill="#1a1915" />
                    <g fill="#1a1915"><rect x="216" y="16" width="56" height="14" rx="4" /><rect x="560" y="16" width="56" height="14" rx="4" /><rect x="700" y="16" width="56" height="14" rx="4" /></g>
                    <path d="M330 28 L362 4 L394 28 M346 2 H378" fill="none" stroke="#1a1915" strokeWidth="4" strokeLinecap="round" strokeLinejoin="round" />
                    <path d="M52 82 L68 62 H128 V122 H38 Q40 98 52 82 Z" fill="#cfe5f3" stroke="#1a1915" strokeWidth="4" strokeLinejoin="round" />
                    <path d="M74 72 L60 104 M100 120 L86 94" stroke="#fffefa" strokeWidth="3" strokeLinecap="round" />
                    <rect x="84" y="134" width="22" height="22" rx="5" fill="#fffefa" stroke="#1a1915" strokeWidth="3" /><circle cx="95" cy="141" r="3.5" fill="#1a1915" />
                    <circle cx="40" cy="150" r="10" fill="#fffefa" stroke="#1a1915" strokeWidth="4" />
                    <rect x="142" y="66" width="46" height="164" rx="5" fill="none" stroke="#1a1915" strokeWidth="3" />
                    <rect x="150" y="78" width="30" height="44" rx="4" fill="#cfe5f3" stroke="#1a1915" strokeWidth="3" />
                    <g><rect x="210" y="74" width="72" height="62" rx="9" fill="#fffefa" stroke="#1a1915" strokeWidth="4" /><rect x="216" y="80" width="60" height="50" rx="5" fill="#cfe5f3" stroke="#1a1915" strokeWidth="2.5" /><path d="M216 96 H276" stroke="#1a1915" strokeWidth="2.5" /><path d="M256 96 V104 M266 96 V104" stroke="#1a1915" strokeWidth="2" strokeLinecap="round" /><circle cx="256" cy="107" r="3" fill="none" stroke="#1a1915" strokeWidth="2" /><circle cx="266" cy="107" r="3" fill="none" stroke="#1a1915" strokeWidth="2" /><rect x="221" y="114" width="20" height="16" rx="6" fill="#d9d3c3" stroke="#1a1915" strokeWidth="2" /><rect x="251" y="114" width="20" height="16" rx="6" fill="#d9d3c3" stroke="#1a1915" strokeWidth="2" /><path d="M240 126 L254 104 M248 128 L258 112" stroke="#fffefa" strokeWidth="3.5" strokeLinecap="round" /><path d="M216 133 H276" stroke="#1a1915" strokeWidth="4" strokeLinecap="round" /></g>
                    <g><rect x="294" y="74" width="72" height="62" rx="9" fill="#fffefa" stroke="#1a1915" strokeWidth="4" /><rect x="300" y="80" width="60" height="50" rx="5" fill="#cfe5f3" stroke="#1a1915" strokeWidth="2.5" /><path d="M300 96 H360" stroke="#1a1915" strokeWidth="2.5" /><path d="M340 96 V104 M350 96 V104" stroke="#1a1915" strokeWidth="2" strokeLinecap="round" /><circle cx="340" cy="107" r="3" fill="none" stroke="#1a1915" strokeWidth="2" /><circle cx="350" cy="107" r="3" fill="none" stroke="#1a1915" strokeWidth="2" /><rect x="305" y="114" width="20" height="16" rx="6" fill="#d9d3c3" stroke="#1a1915" strokeWidth="2" /><rect x="335" y="114" width="20" height="16" rx="6" fill="#d9d3c3" stroke="#1a1915" strokeWidth="2" /><path d="M324 126 L338 104 M332 128 L342 112" stroke="#fffefa" strokeWidth="3.5" strokeLinecap="round" /><path d="M300 133 H360" stroke="#1a1915" strokeWidth="4" strokeLinecap="round" /></g>
                    <g><rect x="486" y="74" width="72" height="62" rx="9" fill="#fffefa" stroke="#1a1915" strokeWidth="4" /><rect x="492" y="80" width="60" height="50" rx="5" fill="#cfe5f3" stroke="#1a1915" strokeWidth="2.5" /><path d="M492 96 H552" stroke="#1a1915" strokeWidth="2.5" /><path d="M532 96 V104 M542 96 V104" stroke="#1a1915" strokeWidth="2" strokeLinecap="round" /><circle cx="532" cy="107" r="3" fill="none" stroke="#1a1915" strokeWidth="2" /><circle cx="542" cy="107" r="3" fill="none" stroke="#1a1915" strokeWidth="2" /><rect x="497" y="114" width="20" height="16" rx="6" fill="#d9d3c3" stroke="#1a1915" strokeWidth="2" /><rect x="527" y="114" width="20" height="16" rx="6" fill="#d9d3c3" stroke="#1a1915" strokeWidth="2" /><path d="M516 126 L530 104 M524 128 L534 112" stroke="#fffefa" strokeWidth="3.5" strokeLinecap="round" /><path d="M492 133 H552" stroke="#1a1915" strokeWidth="4" strokeLinecap="round" /></g>
                    <g><rect x="570" y="74" width="72" height="62" rx="9" fill="#fffefa" stroke="#1a1915" strokeWidth="4" /><rect x="576" y="80" width="60" height="50" rx="5" fill="#cfe5f3" stroke="#1a1915" strokeWidth="2.5" /><path d="M576 96 H636" stroke="#1a1915" strokeWidth="2.5" /><path d="M616 96 V104 M626 96 V104" stroke="#1a1915" strokeWidth="2" strokeLinecap="round" /><circle cx="616" cy="107" r="3" fill="none" stroke="#1a1915" strokeWidth="2" /><circle cx="626" cy="107" r="3" fill="none" stroke="#1a1915" strokeWidth="2" /><rect x="581" y="114" width="20" height="16" rx="6" fill="#d9d3c3" stroke="#1a1915" strokeWidth="2" /><rect x="611" y="114" width="20" height="16" rx="6" fill="#d9d3c3" stroke="#1a1915" strokeWidth="2" /><path d="M600 126 L614 104 M608 128 L618 112" stroke="#fffefa" strokeWidth="3.5" strokeLinecap="round" /><path d="M576 133 H636" stroke="#1a1915" strokeWidth="4" strokeLinecap="round" /></g>
                    <g><rect x="654" y="74" width="72" height="62" rx="9" fill="#fffefa" stroke="#1a1915" strokeWidth="4" /><rect x="660" y="80" width="60" height="50" rx="5" fill="#cfe5f3" stroke="#1a1915" strokeWidth="2.5" /><path d="M660 96 H720" stroke="#1a1915" strokeWidth="2.5" /><path d="M700 96 V104 M710 96 V104" stroke="#1a1915" strokeWidth="2" strokeLinecap="round" /><circle cx="700" cy="107" r="3" fill="none" stroke="#1a1915" strokeWidth="2" /><circle cx="710" cy="107" r="3" fill="none" stroke="#1a1915" strokeWidth="2" /><rect x="665" y="114" width="20" height="16" rx="6" fill="#d9d3c3" stroke="#1a1915" strokeWidth="2" /><rect x="695" y="114" width="20" height="16" rx="6" fill="#d9d3c3" stroke="#1a1915" strokeWidth="2" /><path d="M684 126 L698 104 M692 128 L702 112" stroke="#fffefa" strokeWidth="3.5" strokeLinecap="round" /><path d="M660 133 H720" stroke="#1a1915" strokeWidth="4" strokeLinecap="round" /></g>
                    <g><rect x="760" y="74" width="80" height="62" rx="9" fill="#fffefa" stroke="#1a1915" strokeWidth="4" /><rect x="766" y="80" width="68" height="50" rx="5" fill="#cfe5f3" stroke="#1a1915" strokeWidth="2.5" /><path d="M766 96 H834" stroke="#1a1915" strokeWidth="2.5" /><path d="M814 96 V104 M824 96 V104" stroke="#1a1915" strokeWidth="2" strokeLinecap="round" /><circle cx="814" cy="107" r="3" fill="none" stroke="#1a1915" strokeWidth="2" /><circle cx="824" cy="107" r="3" fill="none" stroke="#1a1915" strokeWidth="2" /><rect x="771" y="114" width="20" height="16" rx="6" fill="#d9d3c3" stroke="#1a1915" strokeWidth="2" /><rect x="809" y="114" width="20" height="16" rx="6" fill="#d9d3c3" stroke="#1a1915" strokeWidth="2" /><path d="M790 126 L804 104 M798 128 L808 112" stroke="#fffefa" strokeWidth="3.5" strokeLinecap="round" /><path d="M766 133 H834" stroke="#1a1915" strokeWidth="4" strokeLinecap="round" /></g>
                    <path d="M24 168 H872 M24 194 H872" stroke="#1a1915" strokeWidth="3" />
                    <path d="M30 181 H866" stroke="#8a8373" strokeWidth="2" strokeDasharray="3 9" strokeLinecap="round" />
                    <path d="M96 54 H852" stroke="#1a1915" strokeWidth="2" />
                    <path d="M200 54 V236 M748 54 V236" stroke="#1a1915" strokeWidth="2" />
                    <g fill="#1a1915"><circle cx="212" cy="60" r="1.8" /><circle cx="212" cy="230" r="1.8" /><circle cx="236" cy="60" r="1.8" /><circle cx="236" cy="230" r="1.8" /><circle cx="260" cy="60" r="1.8" /><circle cx="260" cy="230" r="1.8" /><circle cx="284" cy="60" r="1.8" /><circle cx="284" cy="230" r="1.8" /><circle cx="308" cy="60" r="1.8" /><circle cx="308" cy="230" r="1.8" /><circle cx="332" cy="60" r="1.8" /><circle cx="332" cy="230" r="1.8" /><circle cx="356" cy="60" r="1.8" /><circle cx="356" cy="230" r="1.8" /><circle cx="500" cy="60" r="1.8" /><circle cx="500" cy="230" r="1.8" /><circle cx="524" cy="60" r="1.8" /><circle cx="524" cy="230" r="1.8" /><circle cx="548" cy="60" r="1.8" /><circle cx="548" cy="230" r="1.8" /><circle cx="572" cy="60" r="1.8" /><circle cx="572" cy="230" r="1.8" /><circle cx="596" cy="60" r="1.8" /><circle cx="596" cy="230" r="1.8" /><circle cx="620" cy="60" r="1.8" /><circle cx="620" cy="230" r="1.8" /><circle cx="644" cy="60" r="1.8" /><circle cx="644" cy="230" r="1.8" /><circle cx="668" cy="60" r="1.8" /><circle cx="668" cy="230" r="1.8" /><circle cx="692" cy="60" r="1.8" /><circle cx="692" cy="230" r="1.8" /><circle cx="716" cy="60" r="1.8" /><circle cx="716" cy="230" r="1.8" /><circle cx="740" cy="60" r="1.8" /><circle cx="740" cy="230" r="1.8" /><circle cx="764" cy="60" r="1.8" /><circle cx="764" cy="230" r="1.8" /><circle cx="788" cy="60" r="1.8" /><circle cx="788" cy="230" r="1.8" /><circle cx="812" cy="60" r="1.8" /><circle cx="812" cy="230" r="1.8" /><circle cx="836" cy="60" r="1.8" /><circle cx="836" cy="230" r="1.8" /></g>
                    <rect x="218" y="200" width="86" height="30" rx="4" fill="#fbfaf5" stroke="#1a1915" strokeWidth="2.5" /><rect x="598" y="200" width="86" height="30" rx="4" fill="#fbfaf5" stroke="#1a1915" strokeWidth="2.5" /><path d="M224 204 V226 M231 204 V226 M238 204 V226 M245 204 V226 M252 204 V226 M259 204 V226 M266 204 V226 M273 204 V226 M280 204 V226 M287 204 V226 M294 204 V226 M604 204 V226 M611 204 V226 M618 204 V226 M625 204 V226 M632 204 V226 M639 204 V226 M646 204 V226 M653 204 V226 M660 204 V226 M667 204 V226 M674 204 V226 " stroke="#1a1915" strokeWidth="2" strokeLinecap="round" />
                    <g transform="translate(330 202) scale(0.5) translate(-12 -4)"><path fillRule="evenodd" d="M19 4H45a7 7 0 0 1 7 7V36a6 6 0 0 0 0 12V53a7 7 0 0 1-7 7H19a7 7 0 0 1-7-7V48a6 6 0 0 0 0-12V11a7 7 0 0 1 7-7zM26 22a6 6 0 1 0 12 0a6 6 0 1 0-12 0z" fill="#1a1915" /></g>
                    <rect x="0" y="212" width="26" height="12" rx="3" fill="#1a1915" /><path d="M38 96 L18 88 M18 80 V100" stroke="#1a1915" strokeWidth="4" strokeLinecap="round" />
                    <rect x="72" y="50" width="52" height="9" rx="2" fill="#1a1915" /><circle cx="40" cy="204" r="5" fill="#fffefa" stroke="#1a1915" strokeWidth="3" />
                    <rect x="404" y="48" width="42" height="8" rx="3" fill="#fffefa" stroke="#1a1915" strokeWidth="2.5" />
                    <text x="842" y="220" textAnchor="end" fontFamily="var(--mono)" fontSize="15" fontWeight="700" letterSpacing="1.5" fill="#1a1915">RP 01</text>
                    <rect x="378" y="58" width="94" height="176" fill="#fffefa" stroke="#1a1915" strokeWidth="5" /><rect x="384" y="236" width="82" height="8" fill="#5c584e" />
                    <path d="M425 72 V226" stroke="#d9d3c3" strokeWidth="4" strokeLinecap="round" />
                    <path d="M368 96 V200 M482 96 V200" stroke="#1a1915" strokeWidth="4" strokeLinecap="round" />
                  </svg>
                  <div style={{ position: 'absolute', left: '381px', top: '61px', width: '44px', height: '170px', boxSizing: 'border-box', background: '#f4c39a', border: '3px solid #1a1915', transition: 'transform 520ms cubic-bezier(0.2,0,0,1)', transform: v.doorL }}><div style={{ margin: '14px 8px', height: '52px', border: '3px solid #1a1915', borderRadius: '5px', background: '#cfe5f3' }}></div></div>
                  <div style={{ position: 'absolute', left: '425px', top: '61px', width: '44px', height: '170px', boxSizing: 'border-box', background: '#f4c39a', border: '3px solid #1a1915', transition: 'transform 520ms cubic-bezier(0.2,0,0,1)', transform: v.doorR }}><div style={{ margin: '14px 8px', height: '52px', border: '3px solid #1a1915', borderRadius: '5px', background: '#cfe5f3' }}></div></div>
                  <div className={v.puffCls} style={{ position: 'absolute', left: '140px', top: '200px', width: '200px', height: '70px', opacity: '0' }}>
                    <svg width="200" height="70" viewBox="0 0 200 70" aria-hidden><path d="M20 58 a16 16 0 0 1 10 -28 a20 20 0 0 1 36 -6 a18 18 0 0 1 30 10 a14 14 0 0 1 4 24 Z" fill="#fbfaf5" stroke="#1a1915" strokeWidth="3.5" strokeLinejoin="round" /><path d="M120 60 a12 12 0 0 1 10 -20 a15 15 0 0 1 28 0 a12 12 0 0 1 2 20 Z" fill="#fbfaf5" stroke="#1a1915" strokeWidth="3.5" strokeLinejoin="round" /></svg>
                  </div>
                  <div className={v.puffCls} style={{ position: 'absolute', left: '580px', top: '204px', width: '200px', height: '70px', opacity: '0', animationDelay: '120ms' }}>
                    <svg width="200" height="70" viewBox="0 0 200 70" aria-hidden><path d="M30 60 a14 14 0 0 1 8 -24 a18 18 0 0 1 32 -4 a16 16 0 0 1 26 12 a12 12 0 0 1 2 16 Z" fill="#fbfaf5" stroke="#1a1915" strokeWidth="3.5" strokeLinejoin="round" /></svg>
                  </div>
                </div>
              </div>

              <div style={{ position: 'absolute', left: '0', right: '0', top: '736px', height: '64px', background: '#e8e4d8', borderTop: '5px solid #1a1915' }}></div>
              <div style={{ position: 'absolute', left: '0', right: '0', top: '756px', borderTop: '3px dashed #8a8373' }}></div>

              <div style={{ position: 'absolute', left: '503px', top: '580px', width: '144px', height: '180px', transition: 'opacity 360ms cubic-bezier(0.2,0,0,1), transform 520ms cubic-bezier(0.2,0,0,1)', opacity: v.chOpacity, transform: v.chMove }}>
                <img src={v.chSrc} alt={who} style={{ width: '144px', height: '180px', display: 'block' }} />
              </div>

              <div style={{ position: 'absolute', left: '662px', top: '560px', width: 'max-content', maxWidth: '240px', transition: 'opacity 260ms cubic-bezier(0.2,0,0,1), transform 260ms cubic-bezier(0.2,0,0,1)', opacity: v.bubbleOpacity, transform: v.bubbleMove }}>
                <div className="ld__bubble">
                  <div className="ld__who">{who}</div>
                  <div className="ld__line1">{v.line1}</div>
                  <div className="ld__line2">{v.line2}</div>
                </div>
              </div>

              <div style={{ position: 'absolute', inset: '0', pointerEvents: 'none', transform: v.fgMove, opacity: v.fgOpacity, transition: v.trFg }}>
                <div style={{ position: 'absolute', left: '-70px', top: '0', width: '84px', height: '800px', background: '#1a1915' }}></div>
                <div style={{ position: 'absolute', left: '-100px', top: '120px', width: '144px', height: '26px', background: '#1a1915' }}></div>
                <div style={{ position: 'absolute', left: '1124px', top: '0', width: '84px', height: '800px', background: '#1a1915' }}></div>
                <div style={{ position: 'absolute', left: '1094px', top: '120px', width: '144px', height: '26px', background: '#1a1915' }}></div>
              </div>
            </div>
            </div>
          </div>

          <div style={{ position: 'absolute', inset: '0', background: '#14130f', pointerEvents: 'none', opacity: v.blackOpacity, transition: v.trBlack }}></div>
          <div style={{ position: 'absolute', left: '0', right: '0', top: '0', height: '76px', background: '#14130f', transform: v.barTop, transition: v.trBars }}></div>
          <div style={{ position: 'absolute', left: '0', right: '0', bottom: '0', height: '76px', background: '#14130f', transform: v.barBot, transition: v.trBars }}></div>
        </div>
      <div style={{ position: 'absolute', left: 0, right: 0, top: 0, display: 'flex', justifyContent: 'space-between', alignItems: 'center', padding: '20px 28px', height: '36px' }}>
        <img src={lockupUrl} alt="Railpunch" style={{ height: '22px', width: 'auto', display: 'block', transition: 'opacity 400ms', opacity: cine ? 0 : 1 }} />
        {phase < 7 && <button ref={skipRef} type="button" className="ld__ghost" onClick={skip} onFocus={() => { skipHad.current = true }} onBlur={() => { skipHad.current = false }} style={{ color: cine ? 'var(--ld-skip-dim)' : 'var(--ld-ink-2)' }}>{tr('landing.skip')}</button>}
        {replay && phase === 7 && onClose && <button type="button" className="ld__ghost" onClick={onClose} style={{ color: 'var(--ld-ink-2)' }}>{tr('landing.close')}</button>}
      </div>
      <div style={{ flex: 1, display: 'flex', flexDirection: 'column', alignItems: 'center', paddingTop: '24px', gap: '16px' }}>
        <div role="group" aria-label={tr('landing.group')} style={{ display: 'flex', gap: '32px', justifyContent: 'center' }}>
          {tickets.map((t) => (
            <div key={t.id} style={t.style} aria-hidden={t.hidden || undefined}>
              <button ref={t.i === 0 ? firstTk : undefined} type="button" className="ld__tkbtn" onClick={() => pick(t.id)} aria-label={`${t.name}${t.id === 'easy' ? ' ' + tr('easy.beta') : ''} — ${t.lead}`} tabIndex={phase === 7 ? 0 : -1} aria-disabled={phase !== 7}>
                <div className="ld__tkwrap">
                  <div className="ld__tk">
                    <div className="ld__tkHead" aria-hidden />
                    <div className="ld__tkMain">
                      <div className="ld__mono ld__tkEn">{t.en}</div>
                      <span className="ld__tkName">{t.name}{t.id === 'easy' && <small className="cabinBeta">{tr('easy.beta')}</small>}</span>
                      <div className="ld__tkLead">{t.lead}</div>
                      <div className="ld__tkDesc">{t.desc}</div>
                    </div>
                    <div className="ld__stub">
                      <div className="ld__hole"><div className="ld__holeRing" style={t.ring} /><div className="ld__chip" style={t.chip} /></div>
                      <div className="ld__stubText">{t.stub}</div>
                    </div>
                  </div>
                </div>
              </button>
            </div>
          ))}
        </div>
        <div className="ld__foot" style={{ opacity: phase >= 7 ? 1 : 0 }}>{phase >= 10 ? tr('landing.final') : tr('landing.foot')}</div>
      </div>
    </div>
    </div>
  )
}
