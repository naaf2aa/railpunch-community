// 이지 「작업 세션」 목록(DESIGN 1.4.1 「작업 세션」 목록): 작업 세션이 둘 이상인 일의 「자세히 보기」에서 연다.
// 머리 「이 일을 하는 작업 세션 {n}」 + 일 이름 · 단계, 줄마다 상태 아이콘·역할·「{agent} · {상태} · {걸린 시간}」·「들여다보기」.
// 차장 없음(과정 화면), 키는 ↑↓ 고르기·↵ 들여다보기(⌘[ 돌아가기는 Easy가 받음).
import { useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { Eye } from 'lucide-react'
import { StatusIcon } from './StatusIcon'
import { call } from './live'
import { t as tr } from './i18n/core'
import { elapsed } from './model'
import { AGENT_NAME, roleLabels, workerOrder, workerStatus, workerSub, type EasyCardView, type EasyWorker, type EasyWorkers as Got, type WorkerWords } from './easyRules'

export function EasyWorkers({ liveToken, ticket, card, title, sample, at = 0, phone, onPeek }: {
  liveToken: string | null; ticket: string; card?: EasyCardView; title: string
  /** 예시 모드(서버 없음) */
  sample?: EasyWorker[]
  /** 처음 고른 줄(들여다보고 돌아왔을 때 그 줄 그대로) */
  at?: number
  phone?: boolean
  onPeek: (w: EasyWorker, role: string, at: number) => void
}) {
  const [rows, setRows] = useState<EasyWorker[] | null>(sample ?? null)
  const [liveCard, setCard] = useState<EasyCardView | null>(null)
  const [fail, setFail] = useState(false)
  const [sel, setSel] = useState(at)
  const btns = useRef<(HTMLButtonElement | null)[]>([])
  useEffect(() => {
    if (sample || !liveToken) return
    let stop = false
    const load = () => call<Got>(liveToken, `/api/easy/cards/${encodeURIComponent(ticket)}/workers`).then((r) => { if (!stop) { setRows(r?.workers ?? []); setCard(r?.card ?? null); setFail(false) } }, () => { if (!stop) setFail(true) })
    void load()
    const id = window.setInterval(load, 5000) // 상태·걸린 시간이 바뀐다
    return () => { stop = true; window.clearInterval(id) }
  }, [liveToken, ticket, sample])
  const list = workerOrder(rows ?? [])
  const roles = roleLabels(list, { base: tr('easy.wk.role'), numbered: (n) => tr('easy.wk.roleN', { n }) })
  // 처음 그릴 때 고른 줄에 초점(돌아왔을 때 그 줄 그대로)
  const focused = useRef(false)
  useEffect(() => {
    if (focused.current || !list.length || phone) return // 휴대폰은 초점 고리 없이(키보드 없음)
    focused.current = true
    btns.current[Math.min(sel, list.length - 1)]?.focus({ preventScroll: false })
  }, [list.length, sel, phone])
  const W: WorkerWords = {
    working: tr('easy.group.working'), waiting: tr('easy.waitingAnswer'), queued: tr('easy.queued'), done: tr('easy.wk.done'), stopped: tr('easy.wk.stopped'), failed: tr('easy.wk.failed'),
    archived: (s) => tr('easy.wk.archived', { summary: s }), finished: (s) => tr('easy.wk.finished', { summary: s }),
  }
  // 머리는 서버가 함께 준 카드(저장소에서 연 지난 일도), 없으면 Easy가 아는 카드
  const cv = liveCard ?? card
  const st = cv?.status
  const step = st?.steps && st.step != null ? st.steps[st.step] : ''
  // 움직이는 것은 한 자리에 하나: 맨 위 일하는 중 줄만
  const moving = list.findIndex((x) => x.state === 'working')
  const onKey = (e: KeyboardEvent) => {
    if (phone || !list.length) return
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      const n = Math.max(0, Math.min(list.length - 1, sel + (e.key === 'ArrowDown' ? 1 : -1)))
      setSel(n); btns.current[n]?.focus()
    }
  }
  return (
    <div className="wk" onKeyDown={onKey}>
      <header className="wk__head">
        <h2 className="wk__title">{tr('easy.wk.title', { n: list.length || cv?.workers || 0 })}</h2>
        <p className="wk__sub">{[title || cv?.title, step].filter(Boolean).join(' · ')}</p>
      </header>
      {fail && !rows && <p className="wk__none">{tr('easy.wk.loadFail')}</p>}
      <ul className="wk__rows">
        {list.map((x, i) => {
          const t0 = Date.parse((x.state === 'done' ? x.doneAt : x.createdAt) ?? '')
          const took = x.state === 'done' || x.state === 'queued' || !Number.isFinite(t0) ? '' : elapsed(t0) // 차례를 기다리는 세션은 아직 걸린 시간이 없다
          const s = workerStatus(x.state)
          return (
            <li key={x.id} className={`wk__row${sel === i ? ' wk__row--sel' : ''}`} onClick={() => setSel(i)}>
              <StatusIcon status={s} size={28} still={i !== moving} />
              <span className="wk__text">
                <span className="wk__role">{roles[i]}</span>
                <span className="wk__line">{workerSub(x, W, { agent: AGENT_NAME(x.agent) || x.agent, took, doneSay: x.id === (cv?.ticket ?? ticket) ? cv?.summary : undefined /* 카드 문장은 첫 일꾼(카드 자신)에게만, 다른 일꾼은 「마침」 */ })}</span>
              </span>
              <button type="button" ref={(el) => { btns.current[i] = el }} className="btn btn--sm wk__peek" aria-label={tr('easy.wk.peekRole', { role: roles[i] })}
                onFocus={() => setSel(i)} onClick={() => onPeek(x, roles[i], i)}>
                <Eye size={14} aria-hidden />{tr('easy.wk.peek')}
              </button>
            </li>
          )
        })}
      </ul>
    </div>
  )
}
