// 프로젝트 설정 「허용한 폴더」 칸의 순수 함수(12/12 ③ diff I, DESIGN 「폴더 카드와 「이 프로젝트에서 계속 허용」」, scripts/projectDirRules.test.ts).
// 서버 GET /api/projects/{id}/dirs(server/permdirs.go): {dirs:[{path, addedAt, addedFrom: mac|phone, device?, fromSession?, missing?, blocked?}], limit}

export interface ProjectDir { path: string; addedAt: string; addedFrom: 'mac' | 'phone' | string; device?: string; fromSession?: string; missing?: boolean; blocked?: string }
export interface ProjectDirsOut { dirs?: ProjectDir[]; limit?: number }

/** 홈 폴더를 ~로(서버 /api/me의 home이 있을 때만, path가 home이거나 home + "/"로 시작할 때만 — 검토) */
export function shortHome(path: string, home?: string): string {
  if (!home || home === '/') return path
  const h = home.replace(/\/+$/, '')
  if (path === h) return '~'
  return path.startsWith(h + '/') ? '~' + path.slice(h.length) : path
}

/** 고정폭 글꼴에서 차지하는 칸: 한글·가나·한자 등 동아시아 넓은 글자는 대체 글꼴로 두 칸쯤 */
const WIDE = /[\u1100-\u115F\u2E80-\uA4CF\uAC00-\uD7A3\uF900-\uFAFF\uFE30-\uFE4F\uFF00-\uFF60\uFFE0-\uFFE6]/
export const cellsOf = (ch: string) => (WIDE.test(ch) ? 2 : 1)
const width = (a: string[]) => a.reduce((n, c) => n + cellsOf(c), 0)
/** 끝에서부터 n칸 안에 드는 글자들 */
function takeEnd(a: string[], n: number): string[] {
  let w = 0, i = a.length
  while (i > 0 && w + cellsOf(a[i - 1]) <= n) w += cellsOf(a[--i])
  return a.slice(i)
}
function takeStart(a: string[], n: number): string[] {
  let w = 0, i = 0
  while (i < a.length && w + cellsOf(a[i]) <= n) w += cellsOf(a[i++])
  return a.slice(0, i)
}

/** 가운데 말줄임(max 칸): 마지막 폴더 이름(/이름)을 먼저 남기고 앞을 줄인다. 이름이 너무 길면 앞 40%·뒤 60%. 넓은 글자는 두 칸. 전체는 툴팁 */
export function midClip(s: string, max: number): string {
  const a = [...s]
  if (!(max > 0) || width(a) <= max) return s
  if (max < 4) return takeEnd(a, max).join('')
  const i = s.lastIndexOf('/')
  const nameW = i > 0 ? width([...s.slice(i)]) : 0
  const tailW = Math.min(nameW && nameW <= max - 4 ? nameW : Math.ceil((max - 1) * 0.6), max - 1)
  const tail = takeEnd(a, tailW)
  const head = takeStart(a, max - 1 - width(tail))
  return head.join('') + '…' + tail.join('')
}

/** 둘째 줄: 「12월 11일 · Mac 화면에서」 + 「 · 폴더 없음」. 기기 이름(device)·blocked는 보이지 않는다(iOS ProjectDirsSection과 같음). 낱말은 부르는 쪽이 준다 */
export function dirSub(d: ProjectDir, L: { date: (iso: string) => string; mac: string; phone: string; missing: string }): string {
  const parts = [L.date(d.addedAt), d.addedFrom === 'phone' ? L.phone : L.mac].filter(Boolean)
  if (d.missing) parts.push(L.missing)
  return parts.join(' · ')
}

/** 칸을 숨길 응답: 허브를 거친 요청(via) 403, 옛 서버(경로 없음) 404·405 */
export const dirsHidden = (status: number | undefined) => status === 403 || status === 404 || status === 405
