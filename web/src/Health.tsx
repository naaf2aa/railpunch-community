// Mac 상태(W9, 서버 S7 health.go GET /api/system). 대시보드 머리의 작은 칩과 누르면 뜨는 세부 상자.
// - 정상이면 칩은 조용히(글자만), 확인 필요(warn)·위험(bad)이면 상태 구멍 색을 쓴다(새 색 없음)
// - 세부: 메모리 압박·스왑·디스크·부하·배터리, 메모리를 많이 쓰는 세션(누르면 그 세션)
// - 30초마다 다시 읽는다(서버도 30초마다 잰다). 서버에 측정이 없으면(503·옛 서버) 칩을 숨긴다
import { useEffect, useRef, useState } from 'react'
import { Activity, Lock } from 'lucide-react'
import { api, RTC } from './live'
import type { SystemStatus } from './model'
import { t as tr } from './i18n/core'
import { mtr } from './macName'
import { wikiKeyLine } from './wikiKey'
import { DecideOffBand } from './gate/DecideSwitch'
import { TOOL_NAME, openSetupHelp, type ToolKey } from './setupHelp.ts'

const POLL = 30_000

export const stateWord = (s: string) => (s === 'bad' ? tr('health.bad') : s === 'warn' ? tr('health.warn') : tr('health.ok'))
const gbOf = (bytes: number) => Math.round((bytes / 1024 ** 3) * 10) / 10
const mb = (n: number) => (n >= 1024 ? `${Math.round((n / 1024) * 10) / 10}GB` : `${n}MB`)

export function useSystemStatus(liveToken: string | null | undefined) {
  const [st, setSt] = useState<SystemStatus | null>(null)
  useEffect(() => {
    if (!liveToken) { setSt(null); return }
    let dead = false
    const load = () => api.system(liveToken).then((s) => { if (!dead) setSt(s) }, () => { if (!dead) setSt(null) })
    void load()
    const iv = window.setInterval(() => { if (document.visibilityState === 'visible') void load() }, POLL)
    return () => { dead = true; window.clearInterval(iv) }
  }, [liveToken])
  return st
}

/** 지표 줄(칩 세부 상자와 설정 「Mac 상태」 칸이 같이 쓴다, W37) */
export function healthRows(st: SystemStatus) {
  const m = st.metrics
  const rows: { k: string; label: string; value: string; state: string }[] = []
  // 메모리 압박은 서버가 단계(1·2·4)만 준다(%는 없음). 값 자리에는 단계 낱말, 상태 낱말은 꼬리 하나만(디자인 판정 W9 ③)
  if (m.memPressure) rows.push({ k: 'mem', label: tr('health.memPressure'), value: m.memPressure.v >= 4 ? tr('health.memVeryHigh') : m.memPressure.v >= 2 ? tr('health.memHigh') : tr('health.memNormal'), state: m.memPressure.state })
  if (m.swap && m.swap.total > 0) rows.push({ k: 'swap', label: tr('health.swap'), value: tr('health.usedOf', { used: gbOf(m.swap.used), total: gbOf(m.swap.total) }), state: m.swap.state })
  for (const d of m.disk ?? []) rows.push({ k: 'disk' + d.path, label: tr('health.disk', { path: d.path.replace(/^\/Users\/[^/]+/, '~') }), value: tr('health.freeGB', { gb: d.freeGB, pct: Math.round(d.pct) }), state: d.state })
  if (m.load) rows.push({ k: 'load', label: tr('health.load'), value: tr('health.loadValue', { v: m.load.v, cores: m.load.cores }), state: m.load.state })
  if (m.battery) rows.push({ k: 'batt', label: tr('health.battery'), value: `${m.battery.pct}%${m.battery.charging ? ` · ${tr('health.charging')}` : m.battery.onAC ? ` · ${tr('health.onAC')}` : ''}`, state: m.battery.state })
  return rows
}

/** 지표 목록(dl). 상태가 ok가 아니면 꼬리에 「· 주의/위험」 */
export function HealthRows({ st, mac }: { st: SystemStatus; /** Mac 화면이면 찾지 못한 도구 줄과 「설치 도우미 열기」 */ mac?: boolean }) {
  const lost = mac ? (['claude', 'codex', 'git'] as ToolKey[]).filter((k) => st.tools?.[k] && !st.tools[k]!.found) : []
  return (
    <>
    <dl className="health__list">
      {healthRows(st).map((r) => (
        <div key={r.k} className={`health__row health__row--${r.state}`}>
          <dt>{r.label}</dt>
          <dd className="num">{r.value}{r.state !== 'ok' && <b className="health__st"> · {stateWord(r.state)}</b>}</dd>
        </div>
      ))}
    </dl>
    {st.decideOff && <DecideOffBand phone={!mac} />}
    <WikiKeyBand k={st.wikiKey} />
    {lost.length > 0 && (
      <p className="health__tools">
        {tr('setupHelp.missingLine', { names: lost.map((k) => TOOL_NAME[k]).join(' · ') })}{' '}
        <button type="button" className="shelp__link" onClick={openSetupHelp}>{tr('setupHelp.openLink')}</button>
      </p>
    )}
    </>
  )
}

/** 위키 열쇠 키체인 한 줄(⑨): Health 상자와 위키 봉인 노트 열기 실패 자리가 같이 쓴다 */
export function WikiKeyBand({ k }: { k: SystemStatus['wikiKey'] }) {
  const l = wikiKeyLine(k)
  if (!l) return null
  return <p className="wkey" role="status"><Lock size={13} className="wkey__icon" aria-hidden /><span>{'key' in l ? tr(l.key) : l.msg}</span></p>
}

export function HealthChip({ liveToken, onPick, nameOf }: { liveToken: string | null | undefined; onPick: (ticket: string) => void; nameOf?: (ticket: string) => string }) {
  const st = useSystemStatus(liveToken)
  const [open, setOpen] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  // Esc나 바깥 누르기로 닫는다(선 설명 상자와 같게)
  useEffect(() => {
    if (!open) return
    const key = (e: KeyboardEvent) => { if (e.key === 'Escape') { setOpen(false); box.current?.querySelector('button')?.focus() } }
    const down = (e: PointerEvent) => { if (!box.current?.contains(e.target as globalThis.Node)) setOpen(false) }
    document.addEventListener('keydown', key)
    document.addEventListener('pointerdown', down)
    return () => { document.removeEventListener('keydown', key); document.removeEventListener('pointerdown', down) }
  }, [open])
  if (!st) return null
  const top = [...st.sessions].sort((a, b) => b.rssMB - a.rssMB).slice(0, 5)
  return (
    <div className="health" ref={box}>
      {/* 주의는 아이콘 + ink 600(대기 구멍은 세션 상태 색이라 쓰지 않음), 위험만 빨간 구멍. 휴대폰은 「Mac」 글자를 남긴다(W9 ④⑤) */}
      <button type="button" className={`btn btn--ghost btn--sm health__chip health__chip--${st.state}`} aria-expanded={open} aria-controls="health-box" onClick={() => setOpen((v) => !v)}
        aria-label={mtr('health.chipLabel', null, { state: stateWord(st.state) })} title={mtr('health.macState', null, { state: stateWord(st.state) })}>
        {st.state === 'bad' ? <span className="hole hole--needs" aria-hidden /> : <Activity size={15} aria-hidden />}
        <span className="health__long">{mtr('health.macState', null, { state: stateWord(st.state) })}</span>
        <span className="health__short" aria-hidden>Mac</span>
      </button>
      {open && (
        <div className="health__box" id="health-box" role="dialog" aria-label={mtr('health.title')}>
          <h2 className="health__h">{mtr('health.title')}</h2>
          <HealthRows st={st} mac={!!liveToken && liveToken !== RTC} />
          {top.length > 0 && (
            <>
              <h3 className="health__sub">{tr('health.topSessions')}</h3>
              <ul className="health__sess">
                {top.map((s) => (
                  <li key={s.id}>
                    <button type="button" className="health__sessBtn" onClick={() => { setOpen(false); onPick(s.ticket) }}>
                      <span className="health__who"><span className="mono">{s.ticket}</span>{nameOf?.(s.ticket) && <span className="health__name">{nameOf(s.ticket)}</span>}</span>
                      <span className="num">{mb(s.rssMB)} · CPU {Math.round(s.cpu)}%</span>
                    </button>
                  </li>
                ))}
              </ul>
            </>
          )}
          <p className="health__foot">{tr('health.foot')}</p>
        </div>
      )}
    </div>
  )
}
