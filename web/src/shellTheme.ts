// 셸 세션 터미널 테마 고르기(밝은 화면용·어두운 화면용 따로, Ghostty의 light:X,dark:Y). 이 기기(브라우저)에만 저장한다.
// 테마 묶음(terminal-themes.json, 약 180KB)은 고를 때나 고른 테마가 있을 때만 불러온다.
import { DEFAULT_PACK, isDark, toXterm, type Packed, type XTheme } from './termThemes'

export type Mode = 'light' | 'dark'
const KEY: Record<Mode, string> = { light: 'rp.shellTheme.light', dark: 'rp.shellTheme.dark' }

export const shellThemeName = (m: Mode): string => localStorage.getItem(KEY[m]) ?? ''

export function setShellTheme(m: Mode, name: string) {
  if (name) localStorage.setItem(KEY[m], name)
  else localStorage.removeItem(KEY[m])
  window.dispatchEvent(new Event('rp-shelltheme'))
}

let all: Promise<Record<string, Packed>> | null = null
export function loadThemes(): Promise<Record<string, Packed>> {
  all ??= import('./terminal-themes.json').then((m) => m.default.themes as Record<string, Packed>)
  return all
}

/** 그 화면 모드에서 셸 세션에 입힐 테마. 고른 게 없으면(기본) null. */
export async function shellTheme(m: Mode): Promise<XTheme | null> {
  const name = shellThemeName(m)
  if (!name) return null
  const p = (await loadThemes())[name]
  return p ? toXterm(p) : null
}

// 「Claude·Codex 세션에도 적용」(기본 꺼짐). 켜면 이 기기의 Claude·Codex 터미널에도 테마를 입히고,
// 서버에 light-ansi·dark-ansi를 알려 새 Claude 세션이 ANSI 색만 쓰게 한다(server/termtheme.go).
const AGENTS_KEY = 'rp.shellTheme.agents'
export const themeAgents = () => localStorage.getItem(AGENTS_KEY) === '1'
export function setThemeAgentsLocal(on: boolean) {
  if (on) localStorage.setItem(AGENTS_KEY, '1')
  else localStorage.removeItem(AGENTS_KEY)
  window.dispatchEvent(new Event('rp-shelltheme'))
}

/** 지금 화면 모드에 입힐 테마 바탕이 어두운가로 Claude ANSI 테마를 정한다. */
export async function claudeThemeFor(m: Mode): Promise<'light-ansi' | 'dark-ansi'> {
  const name = shellThemeName(m)
  const p = (name && (await loadThemes())[name]) || DEFAULT_PACK[m]
  return isDark(p) ? 'dark-ansi' : 'light-ansi'
}

let lastSent = ''
/** 켜져 있으면 서버에 지금 테마를 알린다(같은 값이면 보내지 않는다). */
export async function syncClaudeTheme(m: Mode, send: (agents: boolean, theme: string) => Promise<unknown>, force = false) {
  const on = themeAgents()
  const th = on ? await claudeThemeFor(m) : ''
  const key = `${on}|${th}`
  if (!force && key === lastSent) return
  lastSent = key
  await send(on, th)
}
