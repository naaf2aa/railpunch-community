// 세션 화면 확인 필요 띠(12/12 UI 개편 ③, DESIGN 「질문·권한 카드와 폴더 권한 기억」): 터미널 아래, 둥근 상자 대신 위아래 선 띠(.ask).
// 머리 = 상태 아이콘 + 종류 글자(13px 600 ink) + 기다린 시간. 권한 요청은 한 줄 요약 + [허용] [거절] [더 보기 ▾],
// Claude 질문 도구(질문 하나·한 개 고르기)는 번호 붙은 줄(한 번 누르면 바로 답), 여러 질문은 QuestionCard.
import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react'
import { Check, ChevronDown, ChevronUp, Folder } from 'lucide-react'
import { StatusIcon } from './StatusIcon'
import { QuestionCard } from './QuestionCard'
import { stateSince } from './dashFocus'
import { elapsed, type Ticket } from './model'
import { dirBlockKey, permSummary, splitPerm } from './permCard'
import { t as tr, type Key } from './i18n/core'

type Need = NonNullable<Ticket['need']>

/** 지금 상태가 된 뒤 기다린 시간 글: 1분이 안 됐으면 「방금부터 기다리는 중」(대시보드 띠와 같은 키) */
export function waitedText(t: Pick<Ticket, 'status' | 'doneAt' | 'stateAt' | 'idleAt' | 'createdAt'>, now: number): string {
  const s = stateSince(t)
  const w = elapsed(s, now)
  return w === elapsed(now, now) || w === '—' ? tr('dashboard.waitingNow') : tr('dashboard.waitingFor', { elapsed: w })
}

/** 1분마다 다시 그린다(기다린 시간) */
function useMinute() {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => { const id = setInterval(() => setNow(Date.now()), 60_000); return () => clearInterval(id) }, [])
  return now
}

export function BandWait({ since }: { since: Parameters<typeof waitedText>[0] }) {
  const now = useMinute()
  return <span className="band__wait num">{waitedText(since, now)}</span>
}

/** 띠 머리 줄: 아이콘 + 종류 + 기다린 시간 + (오른쪽 글자 단추) */
export function BandHead({ label, since, right }: { label: string; since: Pick<Ticket, 'status' | 'doneAt' | 'stateAt' | 'idleAt' | 'createdAt'> | null; right?: React.ReactNode }) {
  return (
    <div className="band__head">
      <strong className="ask__kind band__kind"><StatusIcon status="needs" size={24} />{label}</strong>
      {since && <BandWait since={since} />}
      {right}
    </div>
  )
}

/** 번호 붙은 고르기 줄(railpunch_ask와 질문 도구가 같은 꼴). 한 번 누르면 바로 답, 누른 줄은 보내는 동안 테두리 + Check */
export function PickRows({ opts, picked, disabled, lock, onPick }: { opts: string[]; picked: number | null; disabled?: boolean; lock?: boolean; onPick: (i: number) => void }) {
  return (
    <div className="picks">
      {opts.map((o, i) => (
        <button key={i} type="button" className={`pick${picked === i ? ' pick--on' : ''}`} disabled={disabled} aria-disabled={lock || undefined}
          title={i < 4 ? tr('perm.key', { n: i + 1 }) : undefined} onClick={() => onPick(i)}>
          <span className="pick__n num" aria-hidden>{i + 1}</span>
          <span className="pick__t">{o}</span>
          {picked === i && <Check size={16} className="pick__ok" aria-hidden />}
        </button>
      ))}
    </div>
  )
}

/** 초점이 카드 안(입력칸 밖)에 있을 때만 1~4 키로 그 줄을 누른다. 터미널에 초점이 있으면 이 카드로 오지 않는다 */
export function pickKey(e: KeyboardEvent, n: number, go: (i: number) => void) {
  if (e.metaKey || e.ctrlKey || e.altKey) return
  if ((e.target as HTMLElement).closest('input, textarea')) return
  const i = Number(e.key) - 1
  if (Number.isInteger(i) && i >= 0 && i < Math.min(n, 4)) { e.preventDefault(); go(i) }
}

export function NeedBand({ t, need, label, onAnswer, moreN }: {
  t: Ticket
  need: Need
  label: string
  onAnswer: (t: Ticket, optionId: string) => void
  /** 목록·대시보드 「더 보기」로 왔을 때(바뀔 때마다) 더 보기를 펼친다 */
  moreN?: number
}) {
  const [more, setMore] = useState(false)
  const [raw, setRaw] = useState(false)
  const [over, setOver] = useState(false)
  const [picked, setPicked] = useState<number | null>(null)
  const sumRef = useRef<HTMLParagraphElement>(null)
  // 질문이 바뀌면 펼침·고른 줄을 닫는다(펼침은 저장하지 않음)
  const key = `${need.kind}:${need.reqId ?? ''}:${need.question}`
  const seen = useRef(key)
  useEffect(() => { if (seen.current !== key) { seen.current = key; setMore(false); setRaw(false); setPicked(null) } }, [key])
  useEffect(() => { if (moreN) setMore(true) }, [moreN])
  // 요약이 한 줄에 다 들어가지 않을 때만 「원문 보기」(줄바꿈이 있으면 늘)
  useLayoutEffect(() => {
    const el = sumRef.current
    if (!el) return
    const check = () => setOver(need.question.includes('\n') || el.scrollWidth > el.clientWidth + 1)
    check()
    const ro = new ResizeObserver(check)
    ro.observe(el)
    return () => ro.disconnect()
  }, [need.question])

  const perm = need.kind === 'permission' && need.options.length > 0
  const pickOpts = need.kind === 'question' && !need.questions ? need.options.filter((o) => o.id.startsWith('opt:')) : []
  const typeOwn = need.kind === 'question' && !need.questions ? need.options.find((o) => o.id === 'other') : undefined
  const { main, more: moreOpts } = perm ? splitPerm(need.options) : { main: need.options, more: [] }
  // 한 줄 요약: 서버가 준 도구 종류·대상으로 정해진 문장(perm.sum.*), 없으면 서버 text 그대로(대상 줄 없음)
  const sum = perm ? permSummary(need.perm) : null
  const sumText = sum ? tr(`perm.sum.${sum.key}` as Key, sum.vars) : need.question
  const block = perm ? dirBlockKey(need.perm) : null
  // 폴더 카드(DESIGN ③ 「폴더 카드」): 서버가 기억해도 된다고 한 폴더일 때만 Folder 아이콘과 설명 줄. 폴더 문장 자체는 dirs 제안이 실리면 늘(표 「폴더 추가 제안이 실림」)
  const folderCard = !!sum?.folder && need.options.some((o) => o.remember)
  const answer = (id: string) => onAnswer(t, id)
  const pick = (i: number) => { if (picked !== null) return; setPicked(i); answer(pickOpts[i].id) }

  return (
    <div className="ptcard">{/* PaperTickets 카드 그림자 자리 */}<div className={`ask band${perm ? ' band--perm' : ''}`} role="group" aria-label={label}
      onKeyDown={pickOpts.length ? (e) => pickKey(e, pickOpts.length, pick) : undefined}>
      <BandHead label={label} since={t} />
      <div className="band__body">
        <div className="band__sumrow">
          {folderCard && <Folder size={14} className="band__folder" aria-hidden />}
          <p ref={sumRef} className={`ask__q band__sum${pickOpts.length || need.questions ? ' band__sum--q' : ''}`} title={sum ? sumText : need.question}>{sumText}</p>
          {sum?.target && <span className="band__target" title={sum.target}>{sum.target}{sum.plus ? tr('perm.sum.plus', { n: sum.plus }) : ''}</span>}
          {(sum || over) && !pickOpts.length && !need.questions && (
            <button type="button" className="linkbtn band__rawbtn" aria-expanded={raw} onClick={() => setRaw((v) => !v)}>{tr('perm.raw')}</button>
          )}
        </div>
        {folderCard && <p className="band__note">{tr('perm.dirNote')}</p>}
        {raw && <pre className="band__raw">{need.question}</pre>}
        {need.questions ? (
          <QuestionCard questions={need.questions} onSubmit={(a) => answer('answers:' + JSON.stringify(a))} onSkip={() => answer('deny')} />
        ) : pickOpts.length ? (
          <>
            <PickRows opts={pickOpts.map((o) => o.label)} picked={picked} onPick={pick} />
            {typeOwn && <button type="button" className="linkbtn band__own" onClick={() => answer(typeOwn.id)}>{tr('ask.free')}</button>}
          </>
        ) : (
          <div className="ask__opts band__acts">
            {main.map((o) => (
              <button key={o.id} type="button" className={`btn${o.primary ? ' btn--primary' : ''}${o.remember ? ' band__remember' : ''}`} title={o.sub || undefined} onClick={() => answer(o.id)}>{o.label}</button>
            ))}
            {perm && moreOpts.length > 0 && (
              <button type="button" className="btn btn--ghost btn--sm band__morebtn" aria-expanded={more} onClick={() => setMore((v) => !v)}>
                {more ? tr('perm.less') : tr('perm.more')} {more ? <ChevronUp size={12} aria-hidden /> : <ChevronDown size={12} aria-hidden />}
              </button>
            )}
          </div>
        )}
        {block && <p className="band__note band__note--end">{tr(block)}</p>}
        {perm && more && (
          <div className="band__more">
            {moreOpts.map((o) => (
              <div key={o.id} className="band__moreRow">
                <button type="button" className="btn btn--sm" onClick={() => answer(o.id)}>{o.label}</button>
                {o.sub && <span className="band__sub" title={o.sub}>{o.sub}</span>}
              </div>
            ))}
          </div>
        )}
      </div>
    </div></div>
  )
}
