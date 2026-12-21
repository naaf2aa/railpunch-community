// Mac 메뉴바 앱의 전용 창(WKWebView)인가(W46). 앱이 문서 시작 때 window.railpunchApp = { notify: 'on' | 'off' }를 넣고,
// 알림 설정이 바뀌면 window에 'railpunchapp' 사건을 보낸다(앱 R-09-R49와 같은 약속).
// 전용 창에서는 웹 푸시를 쓰지 않는다: Mac 알림은 메뉴바의 Railpunch 아이콘 메뉴에서 켜고 끈다.
import { useEffect, useState } from 'react'

export type AppNotify = 'on' | 'off'
declare global { interface Window { railpunchApp?: { notify?: AppNotify; /** 1.4.1 앱: {type:'openSettings'}로 엔진룸 설정 새 창을 연다 */ settingsWin?: boolean } } }

/** 전용 창이면 Mac 알림 상태, 브라우저면 null */
export function appNotify(): AppNotify | null {
  const a = typeof window !== 'undefined' ? window.railpunchApp : undefined
  if (!a) return null
  return a.notify === 'off' ? 'off' : 'on'
}

export function useAppNotify(): AppNotify | null {
  const [v, setV] = useState(appNotify)
  useEffect(() => {
    const on = () => setV(appNotify())
    window.addEventListener('railpunchapp', on)
    on()
    return () => window.removeEventListener('railpunchapp', on)
  }, [])
  return v
}
