// 휴대폰 「홈 화면에 추가」 안내(1.2.1, DESIGN 「휴대폰 홈 화면에 추가와 Android PWA」 ④)
// 판정은 순수 함수로 두고(scripts/addHome.test.ts), 카드는 AddHomeCard.tsx가 그린다.
export type AddHomeKind = 'ios-safari' | 'ios-other' | 'android-install' | 'android-other'

const KEY = 'rp.addHome' // 'off' = 이 기기에서 다시 띄우지 않음(닫기·설치·appinstalled·standalone으로 열림)

/** 기기와 브라우저. iPad 데스크톱 꼴(UA가 Macintosh)과 Mac은 null — 띄우지 않는다 */
export function addHomeKind(ua: string, canInstall: boolean): AddHomeKind | null {
  if (/iPhone|iPad|iPod/.test(ua)) return /CriOS|FxiOS|EdgiOS|OPiOS|GSA\//.test(ua) ? 'ios-other' : 'ios-safari'
  if (/Android/.test(ua)) return canInstall ? 'android-install' : 'android-other'
  return null
}

/** 처음 목록에서 카드를 띄울지: 휴대폰 웹 + 홈 화면 앱 아님 + 기록 없음 + 이번에 업데이트 카드가 뜨지 않았음 */
export const shouldOffer = (o: { phoneWeb: boolean; kind: AddHomeKind | null; standalone: boolean; off: boolean; updFirst: boolean }) =>
  o.phoneWeb && !!o.kind && !o.standalone && !o.off && !o.updFirst

/** push.ts standalone()과 같은 판정 */
export const isStandalone = () =>
  typeof window !== 'undefined' && (window.matchMedia('(display-mode: standalone)').matches || (navigator as { standalone?: boolean }).standalone === true)

export const addHomeOff = () => { try { return localStorage.getItem(KEY) === 'off' } catch { return false } }
export const setAddHomeOff = () => { try { localStorage.setItem(KEY, 'off') } catch { /* 사생활 모드 */ } }

// Android: beforeinstallprompt를 받아 두었다가 [설치]에서 부른다. 받기 전이면 「Android 그 밖」 문구.
interface InstallPrompt extends Event { prompt: () => Promise<void>; userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }> }
let deferred: InstallPrompt | null = null
const fns = new Set<() => void>()
const fire = () => fns.forEach((f) => f())
export const canInstall = () => !!deferred
export const onAddHome = (fn: () => void) => { fns.add(fn); return () => { fns.delete(fn) } }

if (typeof window !== 'undefined') {
  if (isStandalone()) setAddHomeOff()
  window.addEventListener('beforeinstallprompt', (e) => {
    if (addHomeOff()) return // 이미 끈 기기에서는 브라우저 기본 안내를 막지 않는다
    e.preventDefault()
    deferred = e as InstallPrompt
    fire()
  })
  window.addEventListener('appinstalled', () => { setAddHomeOff(); deferred = null; fire() })
}

/** [설치]: 설치든 취소든 끝나면 다시 띄우지 않는다(취소 = 닫기) */
export async function installApp() {
  const p = deferred
  deferred = null
  setAddHomeOff()
  if (p) { try { await p.prompt(); await p.userChoice } catch { /* 이미 쓴 prompt */ } }
  fire()
}

// 앱 설치 가능 여부와 홈 화면 바로가기 메뉴는 서로 독립적이다.
export function androidMenu(ua: string) {
  if (!/Android/i.test(ua) || /; wv\)|\b(?:EdgA|OPR|UCBrowser|YaBrowser|Whale|NAVER|KAKAOTALK)\//i.test(ua)) return null
  if (/SamsungBrowser\//i.test(ua)) return 'samsung'
  return /Chrome\//i.test(ua) ? 'chrome' : null
}
