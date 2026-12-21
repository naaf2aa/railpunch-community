// 새 버전 확인: 홈 화면 웹 앱은 뒤에 있는 동안 페이지를 살려 두므로, 새로 배포해도
// 앱을 완전히 닫기 전까지 옛 화면이 남는다. 화면이 다시 앞으로 나올 때 index.html의
// 본 스크립트 이름(빌드마다 해시가 바뀜)을 비교해, 다르면 새로 고친다.
// 쓰던 글이 있으면 날리지 않도록 그때는 미루고, 상단에 「새 버전」 단추를 띄워 사용자가 고르게 한다(W24).
// 앱을 열 때와 보이는 동안 10분마다도 본다(12/5 휴대폰이 W8 전 번들로 남아 있던 일).

const MAIN = /\/assets\/main-[\w-]+\.js/

function currentMain(): string | null {
  for (const s of Array.from(document.scripts)) {
    const m = s.src.match(MAIN)
    if (m) return m[0]
  }
  return null
}

// 입력 중이거나 칸에 쓴 글이 있으면 새로 고치지 않는다
function busy(): boolean {
  const a = document.activeElement
  if (a instanceof HTMLElement && (a.isContentEditable || a.tagName === 'INPUT' || a.tagName === 'TEXTAREA')) {
    // 터미널(xterm)의 숨은 입력 칸은 글을 담아 두지 않으므로 바쁜 것으로 보지 않는다
    if (!a.classList.contains('xterm-helper-textarea')) return true
  }
  for (const el of Array.from(document.querySelectorAll('textarea, input[type="text"], input:not([type])'))) {
    if (el.classList.contains('xterm-helper-textarea')) continue
    if ((el as HTMLInputElement | HTMLTextAreaElement).value.trim()) return true
  }
  return false
}

let ready = false
const subs = new Set<(v: boolean) => void>()
/** 새 버전이 있는데 쓰던 글 때문에 미뤘다. 화면이 「새 버전」 단추를 띄운다 */
export function onUpdateReady(f: (v: boolean) => void) { subs.add(f); f(ready); return () => { subs.delete(f) } }
/** 지금 실린 번들 이름(main-xxxxxxxx.js의 해시 앞 8자). 설정 화면에 보인다 */
export function bundleVersion(): string {
  return currentMain()?.replace(/^.*main-/, '').replace(/\.js$/, '').slice(0, 8) ?? 'dev'
}

export function watchForUpdates() {
  if (import.meta.env.DEV) return
  const mine = currentMain()
  if (!mine) return
  let last = 0
  const check = async () => {
    if (document.visibilityState !== 'visible') return
    const now = Date.now()
    if (now - last < 30_000) return
    last = now
    try {
      const r = await fetch('/', { cache: 'no-store', credentials: 'same-origin' })
      if (!r.ok) return
      const m = (await r.text()).match(MAIN)
      if (!m || m[0] === mine) return
      if (!busy()) location.reload()
      else if (!ready) { ready = true; subs.forEach((f) => f(true)) }
    } catch {
      // 연결이 없으면 다음에 다시 본다
    }
  }
  document.addEventListener('visibilitychange', () => void check())
  window.addEventListener('pageshow', (e) => { if (e.persisted) void check() })
  setTimeout(() => void check(), 3000) // 앱을 열 때
  setInterval(() => { last = 0; void check() }, 10 * 60_000) // 오래 켜 둔 화면
}
