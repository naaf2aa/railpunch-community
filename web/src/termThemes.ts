// 셸 세션 터미널 테마(Ghostty 테마, 원본 iTerm2-Color-Schemes, MIT). 의존 없는 순수 함수만 둔다(빌드 스크립트·시험도 이 파일을 쓴다).
//
// 묶음 형식(terminal-themes.json의 themes[이름]): 색 20개, '#' 없는 6자리 hex
//   [0]=background [1]=foreground [2]=cursor-color [3]=selection-background [4..19]=palette 0~15

export type Packed = string[]

export interface XTheme {
  background: string; foreground: string; cursor: string; cursorAccent: string; selectionBackground: string
  black: string; red: string; green: string; yellow: string; blue: string; magenta: string; cyan: string; white: string
  brightBlack: string; brightRed: string; brightGreen: string; brightYellow: string; brightBlue: string; brightMagenta: string; brightCyan: string; brightWhite: string
}

const ANSI = ['black', 'red', 'green', 'yellow', 'blue', 'magenta', 'cyan', 'white'] as const
const HEX = /^#?([0-9a-fA-F]{6})$/

function hex(v: string | undefined): string | null {
  const m = v?.trim().match(HEX)
  return m ? m[1].toLowerCase() : null
}

/** Ghostty 테마 파일 글을 묶음으로. background·foreground·palette 16색이 다 있어야 한다(없으면 null). */
export function parseGhostty(text: string): Packed | null {
  const kv: Record<string, string> = {}
  const pal: (string | null)[] = Array(16).fill(null)
  for (const raw of text.split(/\r?\n/)) {
    const line = raw.trim()
    if (!line || line.startsWith('#')) continue
    const i = line.indexOf('=')
    if (i < 0) continue
    const k = line.slice(0, i).trim(), v = line.slice(i + 1).trim()
    if (k === 'palette') {
      const j = v.indexOf('=')
      const n = Number(v.slice(0, j))
      if (j > 0 && Number.isInteger(n) && n >= 0 && n < 16) pal[n] = hex(v.slice(j + 1))
    } else kv[k] = v
  }
  const bg = hex(kv['background']), fg = hex(kv['foreground'])
  if (!bg || !fg || pal.some((p) => !p)) return null
  const cursor = hex(kv['cursor-color']) ?? fg
  const sel = hex(kv['selection-background']) ?? pal[8]!
  return [bg, fg, cursor, sel, ...(pal as string[])]
}

/** 묶음 → xterm.js theme 객체(palette 0~7 → black~white, 8~15 → bright*). */
export function toXterm(p: Packed): XTheme {
  const c = (i: number) => '#' + p[i]
  const t: Record<string, string> = { background: c(0), foreground: c(1), cursor: c(2), cursorAccent: c(0), selectionBackground: c(3) }
  ANSI.forEach((name, i) => {
    t[name] = c(4 + i)
    t['bright' + name[0].toUpperCase() + name.slice(1)] = c(12 + i)
  })
  return t as unknown as XTheme
}

function lum(h: string): number {
  const ch = [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16) / 255).map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4))
  return 0.2126 * ch[0] + 0.7152 * ch[1] + 0.0722 * ch[2]
}

/** 바탕이 어두운 테마인가(어두운 화면용 목록에 먼저 보인다). */
export const isDark = (p: Packed) => lum(p[0]) < 0.18

/** 글자·바탕 대비(WCAG). 4.5보다 낮으면 화면에서 경고한다. */
export function contrast(a: string, b: string): number {
  const [x, y] = [lum(a.replace('#', '')), lum(b.replace('#', ''))].sort((m, n) => n - m)
  return (x + 0.05) / (y + 0.05)
}

/** Railpunch 기본 터미널 색(화면 토큰 vercel-monochrome과 같은 바탕·글자·선택 색). 테마를 고르지 않으면 이 색. */
export const DEFAULT_PACK: Record<'light' | 'dark', Packed> = {
  light: ['ffffff', '000000', '000000', 'cce0f5',
    '17191b', 'c4352a', '22654a', '8a6500', '2c5d9e', '7a3f9a', '1f6f78', 'cfd4d8',
    '5b6268', 'd8463a', '2e7d5c', 'a87b00', '3a72bd', '9150b3', '2a8792', 'f6f6f2'],
  dark: ['000000', 'ededed', 'ededed', '1e3a5f',
    '2a2f34', 'f07a6e', '5fc08e', 'e0b54a', '6ea2e6', 'c08ae0', '5ec2cc', 'cfd4d8',
    '7d868e', 'ff968b', '7fd6a6', 'f0c860', '8cb8f0', 'd3a6ee', '7fd6de', 'f6f6f2'],
}
