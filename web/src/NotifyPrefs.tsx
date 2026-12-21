import { useEffect, useState } from 'react'
import { api } from './live'
import { enablePush, onPushLink, pushState, type PushState } from './push'
import { appNotify } from './appWindow'
import { t } from './i18n/core'
import { mtr } from './macName'
import type { PushPrefs } from './model'

const LABEL: Record<string, [string, string]> = {
  ask: [t('notify.ask'), t('notify.askHint')],
  done: [t('notify.done'), t('notify.doneHint')],
  ticket: [t('notify.ticket'), t('notify.ticketHint')],
  health: [t('notify.health'), t('notify.healthHint')], // 서버 S7 Mac 상태 알림(W9)
}

/** 설정 → 알림: 종류별 켜고 끄기, 데스크톱을 쓰는 중에는 휴대폰 알림 쉬기. 서버에 저장. */
export function NotifyPrefs({ liveToken }: { liveToken: string }) {
  const [p, setP] = useState<(PushPrefs & { kinds: string[] }) | null>(null)
  const [err, setErr] = useState('')
  useEffect(() => { api.pushPrefs(liveToken).then(setP, (e) => setErr((e as Error).message)) }, [liveToken])
  // 이 기기의 알림 구독 상태(W30): 꺼져 있거나, 켰는데 기기에 잇지 못했으면 이 줄에서 다시 켠다
  const [here, setHere] = useState<PushState | null>(null)
  const [linkErr, setLinkErr] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  useEffect(() => { if (!appNotify()) void pushState().then(setHere) }, []) // Mac 전용 창은 웹 푸시 줄을 쓰지 않는다(W46)
  useEffect(() => onPushLink(setLinkErr), [])
  const reenable = async () => {
    setBusy(true)
    try { setHere(await enablePush(liveToken)) } catch (e) { setLinkErr((e as Error).message) } finally { setBusy(false) }
  }
  if (!p) return err ? <p className="life__err" role="alert">{err}</p> : null
  const save = (next: PushPrefs) => {
    setP({ ...p, ...next })
    api.pushPrefs(liveToken, next).then(setP, (e) => setErr((e as Error).message))
  }
  return (
    <div className="notif">
      {(here === 'off' || (here === 'on' && linkErr)) && (
        <div className="set__row notif__here" role={linkErr ? 'alert' : undefined}>
          <div className="set__label">
            <strong>{here === 'off' ? t('push.offHere') : t('push.linkFailed')}</strong>
            <span>{here === 'off' ? t('push.offHereHint') : linkErr}</span>
          </div>
          <button type="button" className="btn btn--sm" disabled={busy} onClick={() => void reenable()}>{here === 'off' ? t('push.turnOn') : t('push.reenable')}</button>
        </div>
      )}
      <div className="set__row">
        <div className="set__label">
          <strong id="nt-desk">{t('notify.deskQuiet')}</strong>
          <span>{t('notify.deskQuietHint')}</span>
        </div>
        <label className="switch">
          <input type="checkbox" aria-labelledby="nt-desk" checked={!p.deskOn} onChange={(e) => save({ off: p.off, deskOn: !e.target.checked })} />
          <span aria-hidden />
        </label>
      </div>
      {p.kinds.filter((k) => LABEL[k]).map((k) => (
        <div className="set__row" key={k}>
          <div className="set__label">
            <strong id={`nt-${k}`}>{k === 'health' ? mtr('notify.health') : LABEL[k][0]}</strong>
            <span>{LABEL[k][1]}</span>
          </div>
          <label className="switch">
            <input type="checkbox" aria-labelledby={`nt-${k}`} checked={!p.off[k]} onChange={(e) => save({ off: { ...p.off, [k]: !e.target.checked }, deskOn: p.deskOn })} />
            <span aria-hidden />
          </label>
        </div>
      ))}
      <p className="set__note">{t('notify.deviceAlways')}</p>
      <p className="set__note">{t('gate.notifyNoQuick')}</p>
      {err && <p className="life__err" role="alert">{err}</p>}
    </div>
  )
}

/** 데스크톱에서 화면이 보이고 최근 2분 안에 손을 댔으면 30초마다 서버에 알린다(그동안 휴대폰 알림을 쉰다). */
export function startPresence(liveToken: string): () => void {
  const touch = matchMedia('(pointer: coarse)').matches
  if (touch) return () => {}
  let last = Date.now()
  const mark = () => { last = Date.now() }
  const evs = ['pointerdown', 'keydown', 'wheel', 'pointermove'] as const
  evs.forEach((e) => addEventListener(e, mark, { passive: true }))
  const beat = () => {
    if (document.visibilityState === 'visible' && Date.now() - last < 120_000) void api.presence(liveToken).catch(() => {})
  }
  beat()
  const id = setInterval(beat, 30_000)
  return () => { clearInterval(id); evs.forEach((e) => removeEventListener(e, mark)) }
}
