import { useEffect, useState } from 'react'
import { Bell, BellOff, BellRing } from 'lucide-react'
import { disablePush, enablePush, pushState, testPush, type PushState } from './push'
import { t } from './i18n/core'
import { useAppNotify } from './appWindow'

const TIP: Record<PushState, string> = {
  unsupported: t('pushButton.thisBrowserCantReceive'),
  'needs-install': t('pushButton.onIphoneYouCan'),
  off: t('pushButton.turnOnPhoneBrowser'),
  on: t('pushButton.notificationsOnClickTo'),
  denied: t('pushButton.notificationsAreBlockedAllow'),
}

const NO_TOKEN = t('pushButton.notificationsCanBeTurned')

/** 헤더의 알림 종 버튼. 늘 보이고, 서버에 연결되지 않았으면 꺼진 종으로 이유를 알려 준다. */
export function PushButton({ token }: { token: string | null }) {
  const [state, setState] = useState<PushState>('off')
  const [busy, setBusy] = useState(false)
  const [note, setNote] = useState('')
  // Mac 전용 창(W46): 웹 푸시 대신 메뉴바 앱의 Mac 알림 상태를 보이고, 누르면 어디서 켜는지만 알려 준다
  const app = useAppNotify()
  useEffect(() => { if (!app) void pushState().then(setState) }, [app])
  // 켜져 있으면 연결될 때 한 번 다시 등록한다(언어를 바꿨으면 서버가 알림을 그 언어로 보낸다)
  useEffect(() => { if (!app && token && state === 'on') void enablePush(token).catch(() => {}) }, [app, token, state === 'on']) // eslint-disable-line react-hooks/exhaustive-deps

  if (app) {
    const tipApp = app === 'on' ? t('pushButton.appOn') : t('pushButton.appOff')
    const show = () => { setNote(tipApp); window.setTimeout(() => setNote(''), 6000) }
    const AppIcon = app === 'on' ? BellRing : BellOff
    return (
      <span className="pushbtn">
        <button className={`btn btn--ghost btn--icon btn--sm${app === 'on' ? ' pushbtn--on' : ''}`} onClick={show} aria-label={tipApp} title={tipApp}>
          <AppIcon size={18} aria-hidden />
        </button>
        {note && <span className="pushbtn__note" role="status">{note}</span>}
      </span>
    )
  }

  const click = async () => {
    if (!token) { setNote(NO_TOKEN); window.setTimeout(() => setNote(''), 6000); return }
    if (state === 'needs-install' || state === 'denied' || state === 'unsupported') { setNote(TIP[state]); window.setTimeout(() => setNote(''), 6000); return }
    setBusy(true)
    try {
      const next = state === 'on' ? await disablePush(token) : await enablePush(token)
      setState(next)
      if (next === 'on') { await testPush(token); setNote(t('pushButton.testNotificationSent')) }
      else setNote(next === 'off' ? t('pushButton.notificationsTurnedOff') : TIP[next])
    } catch (e) {
      setNote(t('pushButton.couldntTurnOnNotifications', { message: (e as Error).message }))
    } finally {
      setBusy(false)
      window.setTimeout(() => setNote(''), 4000)
    }
  }
  const Icon = !token ? BellOff : state === 'on' ? BellRing : state === 'denied' || state === 'unsupported' ? BellOff : Bell
  const tip = token ? TIP[state] : NO_TOKEN
  return (
    <span className="pushbtn">
      <button className={`btn btn--ghost btn--icon btn--sm${state === 'on' ? ' pushbtn--on' : ''}`} onClick={click} disabled={busy} aria-pressed={state === 'on'} aria-label={tip} title={tip}>
        <Icon size={18} aria-hidden />
      </button>
      {note && <span className="pushbtn__note" role="status">{note}</span>}
    </span>
  )
}
