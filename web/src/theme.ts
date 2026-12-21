// 화면 설정: 테마(시스템·밝게·어둡게)과 터미널 글자 크기. 이 기기(브라우저)에만 저장한다.
import { postApp } from './appBridge'
export type ThemePref = 'system' | 'light' | 'dark'
const THEME_KEY = 'rp.theme'
const FONT_KEY = 'rp.termFont'
export const TERM_FONTS = [12.5, 14.5, 16.5] as const
const dark = window.matchMedia('(prefers-color-scheme: dark)')

export function themePref(): ThemePref {
  try {
    const value = localStorage.getItem(THEME_KEY)
    if (value === 'dark' || value === 'light') return value
  } catch { /* 시스템 밝기 사용 */ }
  return 'system'
}
export const resolvedTheme = (): 'light' | 'dark' => {
  const p = themePref()
  return p === 'system' ? (dark.matches ? 'dark' : 'light') : p
}

// 기존 Mac 앱에도 PaperTickets 창 색을 전달한다.
const tellLook = () => { postApp({ type: 'look', look: 'paper', theme: resolvedTheme(), preference: themePref() }) }

function apply() {
  const t = resolvedTheme()
  document.documentElement.dataset.theme = t
  // theme-color 두 줄(밝게·어둡게 media): 「시스템」이면 각자 제 색, 앱에서 고른 테마면 둘 다 그 색(Android 주소창·작업 전환, ⑤)
  const forced = themePref() !== 'system'
  document.querySelectorAll('meta[name="theme-color"]').forEach((m) => {
    const isDark = forced ? t === 'dark' : m.getAttribute('media')?.includes('dark') ?? t === 'dark'
    m.setAttribute('content', isDark ? '#14130f' : '#efece3')
  })
  tellLook()
  window.dispatchEvent(new Event('rp-theme'))
}

export function setThemePref(p: ThemePref) {
  localStorage.setItem(THEME_KEY, p)
  apply()
}

export const termFont = (): number => {
  const v = Number(localStorage.getItem(FONT_KEY))
  return (TERM_FONTS as readonly number[]).includes(v) ? v : 14.5
}
export function setTermFont(px: number) {
  localStorage.setItem(FONT_KEY, String(px))
  window.dispatchEvent(new Event('rp-termfont'))
}

/** 지금 설정·시스템과 입힌 테마가 다르면 다시 입힌다. 미리 불러 둔 화면(⌥Space 부르기 창)이 다른 창에서 바꾼 테마를 놓치지 않게(A15, 12/13) */
export function syncTheme() {
  const root = document.documentElement
  if (root.dataset.theme !== resolvedTheme()) apply()
}

/** 앱이 그려지기 전에 한 번: 깜빡임 없이 테마를 입히고, 시스템 설정이 바뀌거나 다른 창(같은 저장소)에서 테마를 바꾸면 따라간다. */
export function initTheme() {
  apply()
  const again = () => syncTheme()
  dark.addEventListener('change', again)
  // 다른 창(전용 창 설정)에서 테마를 바꾸면 같은 출처의 이 화면에 storage가 온다. 예전엔 「시스템」일 때만 따라가서 부르기 창이 밝게 남았다(A15)
  window.addEventListener('storage', (e) => { if (e.key === THEME_KEY || e.key === null) apply() })
  // 앱 창의 밝게·어둡게가 바뀌어도 change가 늦거나 안 오는 경우가 있어(W55b 짝 창) 창이 앞에 올 때 한 번 더 맞춘다
  window.addEventListener('focus', again)
  document.addEventListener('visibilitychange', again)
}
