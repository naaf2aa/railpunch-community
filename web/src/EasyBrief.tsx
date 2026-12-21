// 아침 브리핑(E5, DESIGN ui16b 「아침 브리핑」·ui18d 결과 줄). Mac 이지 화면 오른쪽 칸 맨 위 「내가 할 일」 자리를 그날 브리핑이 대신한다.
// 차례: 차장 64 · 「아침 브리핑 · {날짜}」 12px · 결과 한 문장 15px 600(서버 text, 없으면 「확인할 것 N · 끝난 일 N · 에이전트 바꿈 N」) · 닫기 X 28.
// 아래: 끝난 줄 다섯까지(+「그 밖에 N」), 바꿈 줄 「02:14 Claude 한도 · Codex가 이어받았습니다」, 막힌 일(오늘 「확인할 것」과 겹치면 뺌).
// 닫기는 그 기기에서만 그날(rp.briefClosed = 브리핑 날짜). 알림 없음. 설정(켜기·시각)은 서버 값이라 기기마다 같다.
import { useEffect, useState } from 'react'
import { X } from 'lucide-react'
import { Chajang } from './Chajang'
import { StatusIcon } from './StatusIcon'
import { call } from './live'
import { locale, t as tr } from './i18n/core'
import type { Key } from './i18n/core'
import { AGENT_NAME, BRIEF_DONE_SHOWN, batchItems, briefBlockedList, briefLine, type EasyBatchItem, type EasyBrief, type EasyBriefSwitch } from './easyRules'

type Row = { kind: string; sessionId: string; reqId?: string; askId?: string; title: string; text?: string; decision?: { question?: string; items?: EasyBatchItem[] } }

export const briefDate = (date: string) => {
  const m = /^(\d{4})-(\d\d)-(\d\d)$/.exec(date)
  return m ? new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3])).toLocaleDateString(locale(), { month: 'long', day: 'numeric', weekday: 'long' }) : date
}
const hhmm = (iso: string) => { const t = Date.parse(iso); return Number.isFinite(t) ? new Date(t).toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }) : '' }
const switchText = (s: EasyBriefSwitch) => {
  const from = AGENT_NAME(s.from), to = AGENT_NAME(s.to)
  const why = s.why === 'limit' || s.why === 'missing' ? tr(`easy.sys.why.${s.why}` as Key, { from }) : tr('easy.sys.switch', { from, to })
  return [hhmm(s.at), why].filter(Boolean).join(' ') + ' · ' + tr('easy.brief.tookOver', { to })
}

export function BriefCard({ brief, review, onClose, onOpen }: { brief: EasyBrief; review: Row[]; onClose: () => void; onOpen: (id: string, title: string) => void }) {
  const line = briefLine(brief, { review: (n) => tr('summon.toReviewN', { n }), done: (n) => tr('easy.brief.doneN', { n }), switched: (n) => tr('easy.brief.switchN', { n }), sep: ' · ' })
  const blocked = briefBlockedList(brief.blocked as Row[], review)
  const more = brief.done.length - BRIEF_DONE_SHOWN
  return (
    <section className="easy__brief" aria-labelledby="easy-brief-line">
      <div className="easy__me">
        <Chajang face={brief.blocked.length ? 'ask' : 'done'} plate="m" size={64} />
        <div className="easy__briefHead">
          <p className="easy__briefDate">{(() => {
            // 날짜는 한 묶음(nowrap): 꺾이면 낱말 안이 아니라 「 · 」 뒤에서 통째로 내려간다(검토 12/12, ja·fr)
            const [pre, post = ''] = tr('easy.brief.head', { date: '\u0000' }).split('\u0000')
            return <>{pre}<span className="easy__briefDay">{briefDate(brief.date)}</span>{post}</>
          })()}</p>
          <p className="easy__headline" id="easy-brief-line">
            {/* 규칙 줄은 마디마다 nowrap(「終わった仕事 / 6」처럼 낱말과 수가 갈리지 않게), 「 ·」는 앞 마디 끝에 붙여 줄이 「·」로 시작하지 않게 */}
            {brief.text?.trim() ? line : line.split(' · ').map((x, i, all) => <span key={i}>{i > 0 && ' '}<span className="easy__briefPart">{x}{i < all.length - 1 && ' ·'}</span></span>)}
          </p>
        </div>
        <button type="button" className="btn btn--ghost btn--icon btn--sm easy__briefX" onClick={onClose} aria-label={tr('easy.brief.close')}><X size={16} aria-hidden /></button>
      </div>
      {(brief.done.length > 0 || brief.switches.length > 0 || blocked.length > 0) && (
        <ul className="easy__rows easy__briefRows">
          {blocked.map((r) => (
            <li key={`${r.kind}:${r.sessionId}:${r.reqId ?? r.askId ?? ''}`} className="easy__briefRow">
              <StatusIcon status="needs" size={16} still />
              <button type="button" className="easy__briefBtn" onClick={() => onOpen(r.sessionId, r.title)}>{r.kind === 'decide' && batchItems(r.decision) && <span className="easy__briefMeta">{tr('easy.batch.tasksN', { n: r.decision!.items!.length })}</span>}{r.decision?.question || r.text || r.title}</button>
            </li>
          ))}
          {brief.done.slice(0, BRIEF_DONE_SHOWN).map((c) => (
            <li key={c.ticket} className="easy__briefRow">
              <button type="button" className="easy__briefBtn" onClick={() => onOpen(c.ticket, c.title)}>{c.summary || c.title}</button>
            </li>
          ))}
          {more > 0 && <li className="easy__briefMore">{tr('summon.moreN', { n: more })}</li>}
          {brief.switches.map((s, i) => <li key={`s${i}`} className="easy__briefSwitch">{switchText(s)}</li>)}
        </ul>
      )}
    </section>
  )
}

/** 설정 「아침 브리핑」: 스위치(기본 꺼짐) + 시각(input type=time, 15분 단위, 기본 07:30). 서버 GET·PATCH /api/easy/prefs brief */
export function BriefSetting({ liveToken }: { liveToken: string }) {
  const [b, setB] = useState<{ on: boolean; at: string } | null>(null)
  const [err, setErr] = useState('')
  // 시각 칸은 draft로 받는다: WebKit 시간 칸은 칸마다 onChange라 「4」를 치면 07:04가 오고, 통제 값이면 07:30으로 되돌아가 「45」를 못 친다
  const [draft, setDraft] = useState<string | null>(null)
  useEffect(() => {
    call<{ brief?: { on: boolean; at: string } }>(liveToken, '/api/easy/prefs').then((d) => setB(d.brief ?? { on: false, at: '07:30' }), () => setB(null))
  }, [liveToken])
  if (!b) return null
  const save = (next: { on?: boolean; at?: string }) => {
    const prev = b
    setB({ ...b, ...next }); setErr('')
    call<{ brief?: { on: boolean; at: string } }>(liveToken, '/api/easy/prefs', { method: 'PATCH', body: JSON.stringify({ brief: next }) })
      .then((d) => { if (d.brief) setB(d.brief) }, () => { setB(prev); setErr(tr('easy.brief.saveFailed')) })
  }
  return (
    <>
      <div className="set__row">
        <div className="set__label">
          <strong id="brief-switch">{tr('easy.brief.title')}</strong>
          <span>{tr('easy.brief.hint')}</span>
        </div>
        <label className="switch">
          <input type="checkbox" checked={b.on} onChange={(e) => save({ on: e.target.checked })} aria-labelledby="brief-switch" />
          <span aria-hidden />
        </label>
      </div>
      {b.on && (
        <div className="set__row set__row--sub">
          <label className="set__label" htmlFor="brief-at"><strong>{tr('easy.brief.time')}</strong></label>
          <input id="brief-at" className="input brief__at" type="time" step={900} value={draft ?? b.at}
            onChange={(e) => { const v = e.target.value; setDraft(v); if (/^([01]\d|2[0-3]):(00|15|30|45)$/.test(v)) save({ at: v }) }}
            onBlur={() => setDraft(null)} />
        </div>
      )}
      {err && <p className="life__err" role="alert">{err}</p>}
    </>
  )
}
