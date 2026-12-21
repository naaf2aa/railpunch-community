// 터미널 링크(W53, 12/6 사용자 신고 「데스크톱 전용 창에서 링크가 작동하지 않는다」).
// Claude Code 등이 내는 OSC 8 링크는 xterm 기본 처리(confirm → 빈 window.open() → location 바꾸기)를 탔고,
// 전용 창은 빈 window.open()을 막아(M7b) 아무 일도 없었다. 그래서 OSC 8과 글자 속 주소 모두 여기서 연다.
//  - http·https·mailto만 연다. file:, javascript: 등은 무시한다
//  - 보이는 글자와 실제 주소가 다를 수 있으니(피싱) 마우스를 올리면 실제 주소를 보여 준다
//  - confirm 없이 바로 새 탭(전용 창은 기본 브라우저)으로
//  - 파일(file:// 링크와 글자 속 절대 경로)은 절대로 실행·열지 않는다(12/6 사용자 결정):
//    세션 프로젝트 폴더 안이면 파일 칸에서 보기, 밖이면 Mac 전용 창에서만 Finder에서 보여 주기(앱 M7c RevealHandler, 선택만),
//    (휴대폰 포함 기기 제한 없음), 밖이면서 브라우저·휴대폰이면 경로 복사
import { inAppWindow, postApp } from './appBridge.ts'

const OK = new Set(['http:', 'https:', 'mailto:'])

/** 열어도 되는 주소면 정규화한 주소, 아니면 null */
export function safeLink(uri: string): string | null {
  const s = uri.trim()
  if (!s || /[\u0000-\u001f\u007f]/.test(s)) return null
  let u: URL
  try { u = new URL(s) } catch { return null }
  if (!OK.has(u.protocol)) return null
  if (u.protocol !== 'mailto:' && !u.hostname) return null
  return u.href
}

/** 마우스를 올렸을 때 보일 글: 열 수 있으면 실제 주소, 아니면 null(열지 않음) */
export function linkHint(uri: string): string | null {
  const href = safeLink(uri)
  if (!href) return null
  return href.startsWith('mailto:') ? href : decodeURI(href)
}

/** file:// 링크면 Mac의 절대 경로(디코딩), 아니면 null. 다른 호스트(file://server/…)는 받지 않는다 */
export function filePath(uri: string): string | null {
  let u: URL
  try { u = new URL(uri.trim()) } catch { return null }
  if (u.protocol !== 'file:' || (u.hostname && u.hostname !== 'localhost')) return null
  let p: string
  try { p = decodeURIComponent(u.pathname) } catch { return null }
  if (!p.startsWith('/') || /[\u0000-\u001f]/.test(p)) return null
  return p
}

/** dir 안의 경로면 dir 기준 상대 경로(dir 자신은 ''), 밖이면 null. ..은 정리한 뒤 본다 */
export function relIn(dir: string | undefined, abs: string): string | null {
  if (!dir || !dir.startsWith('/')) return null
  const norm = (s: string) => {
    const out: string[] = []
    for (const part of s.split('/')) {
      if (!part || part === '.') continue
      if (part === '..') out.pop()
      else out.push(part)
    }
    return out
  }
  const d = norm(dir), a = norm(abs)
  if (a.length < d.length || d.some((x, i) => a[i] !== x)) return null
  return a.slice(d.length).join('/')
}

/** 끝에 붙은 :줄:칸과 문장 부호를 뗀다 */
function trimPath(p: string): string {
  return p.replace(/(:\d+){1,2}$/, '').replace(/[.,:;!?]+$/, '')
}

/** 한 줄 글자에서 절대 경로(/로 시작, 두 마디 이상)를 찾는다. 주소(https://…) 안이나 /help 같은 한 마디 명령은 빼고 */
export function findPaths(line: string): { start: number; end: number; path: string }[] {
  const out: { start: number; end: number; path: string }[] = []
  const re = /(^|[\s'"`(=\[])(\/[^\s/'"`<>()[\]{}|,;*?]+(?:\/[^\s/'"`<>()[\]{}|,;*?]*)+)/g
  for (let m; (m = re.exec(line)); ) {
    const raw = m[2]
    const path = trimPath(raw)
    if (path.split('/').filter(Boolean).length < 2) continue
    const start = m.index + m[1].length
    out.push({ start, end: start + path.length, path: path.replace(/\/+$/, '') || '/' })
  }
  return out
}

/** Mac 전용 창이면 앱에 Finder에서 보여 달라고 넘긴다(앱 M7c, appBridge). 넘겼으면 true */
export const canReveal = inAppWindow
export const revealInFinder = (path: string) => postApp({ type: 'reveal', path })

export function openLink(uri: string): boolean {
  const href = safeLink(uri)
  if (!href) return false
  window.open(href, '_blank', 'noopener,noreferrer')
  return true
}
