// 중대 결정 확인 켜고 끄기(12/11 사용자 요청, 서버 decide_switch.go. 화면 이름은 「중대 결정 확인」, 검토).
// Mac 화면: 설정 칸 한 줄 + 스위치. 끌 때 확인 창 한 번(관문 통과는 요구하지 않음 — 승인 길이 깨졌을 때 교착이 되므로).
// 휴대폰: 바꾸지 못하고 꺼졌을 때 띠만 보인다(서버도 POST를 403으로 막는다).
import { useCallback, useEffect, useState } from 'react'
import { ShieldOff } from 'lucide-react'
import { api, RTC } from '../live'
import { t as tr } from '../i18n/core'
import { appNotify } from '../appWindow'
import './gate.css'

/** 꺼짐 띠(설정 칸·서버 상태 상자가 같이 쓴다). 세션 「꺼짐」 띠(.gatedead)와 같은 모양 + 위 여백.
 *  휴대폰은 바꿀 수 없으니 「Mac 화면의 설정에서 다시 켤 수 있습니다」를 붙인다 */
export function DecideOffBand({ phone = false }: { phone?: boolean }) {
  return <p className="gatedead gatedead--box" role="status"><ShieldOff size={14} aria-hidden /><span>{tr(phone ? 'gate.switchOffBandPhone' : 'gate.switchOffBand')}</span></p>
}

// 켜짐 값은 Mac 하나에 하나라, 설정의 스위치·띠·「에이전트」 탭 점이 같은 값을 보게 모듈에 하나 둔다(12/12 B2).
// undefined = 아직 모름, null = 옛 서버(404)라 칸을 그리지 않음
const known = new Map<string, boolean | null>()
const loading = new Map<string, Promise<void>>()
const subs = new Set<() => void>()
// 요청 번호: 서버에 묻는 동안 스위치를 바꾸면(set) 번호가 올라가, 늦게 온 옛 값이 새 값을 덮지 않는다
const seq = new Map<string, number>()
const put = (token: string, v: boolean | null) => { known.set(token, v); subs.forEach((f) => f()) }
function load(token: string): Promise<void> {
  let p = loading.get(token)
  if (!p) {
    const n = seq.get(token) ?? 0
    const late = () => (seq.get(token) ?? 0) !== n
    p = api.decideSwitch(token).then((r) => { if (!late()) put(token, r.on) }, () => { if (!late()) put(token, null) }).finally(() => loading.delete(token))
    loading.set(token, p)
  }
  return p
}

/** 중대 결정 확인 켜짐(true)·꺼짐(false)·모름/옛 서버(null). 처음 쓰는 곳이 서버에 묻고, 바뀌면 같이 쓰는 곳이 다 다시 그린다 */
export function useDecideOn(liveToken: string | null | undefined): [boolean | null, (v: boolean) => void] {
  const [, bump] = useState(0)
  useEffect(() => {
    const f = () => bump((n) => n + 1)
    subs.add(f)
    if (liveToken) void load(liveToken)
    return () => { subs.delete(f) }
  }, [liveToken])
  const set = useCallback((v: boolean) => { if (liveToken) { seq.set(liveToken, (seq.get(liveToken) ?? 0) + 1); put(liveToken, v) } }, [liveToken])
  return [liveToken ? known.get(liveToken) ?? null : null, set]
}

/** band: 꺼졌을 때 띠만(스위치 없음). 휴대폰과 760px 미만 Mac 창의 설정 첫 쪽 맨 위(12/12 DESIGN) */
export function DecideSwitch({ liveToken, band = false }: { liveToken: string; band?: boolean }) {
  const [on, setOn] = useDecideOn(liveToken) // 옛 서버(404)면 null: 칸을 그리지 않는다
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const mac = liveToken !== RTC
  if (on === null) return null
  if (!mac || band) return on ? null : <DecideOffBand phone={!mac} />
  const flip = async (next: boolean) => {
    if (!next && !window.confirm(tr('gate.switchOffConfirm'))) return
    setBusy(true); setErr('')
    try { setOn((await api.decideSwitchSet(liveToken, next, appNotify() !== null ? 'app' : 'browser')).on) } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  return (
    <section className="set" aria-labelledby="set-decide">
      <h2 className="set__head" id="set-decide">{tr('gate.switchTitle')}</h2>
      <div className="set__row">
        <div className="set__label">
          <strong id="decide-switch">{tr('gate.switchTitle')}</strong>
          <span>{tr('gate.switchHint')}</span>
        </div>
        <label className="switch">
          <input type="checkbox" checked={on} disabled={busy} onChange={(e) => void flip(e.target.checked)} aria-labelledby="decide-switch" />
          <span />
        </label>
      </div>
      {!on && <DecideOffBand />}
      {err && <p className="life__err" role="alert">{err}</p>}
    </section>
  )
}
