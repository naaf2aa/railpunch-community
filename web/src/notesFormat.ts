// 업데이트 노트 형식(1.1.4, 사용자 요청 12/8). 원본은 저장소 notes/<판>.<언어>.md(notes/README.md).
// edge(railpun.ch/notes)와 웹(처음 열 때 카드·설정 「업데이트 내용」)이 같이 쓴다. 다른 파일을 불러오지 않는다(웹·node 시험에서 그대로 읽힘).
export const LANGS = ['ko', 'en', 'ja', 'zh-Hans', 'zh-Hant', 'es', 'fr'] as const
export type Lang = (typeof LANGS)[number]
export interface Note { added: string[]; fixed: string[] }
/** 판 → 언어 → 원본 글 */
export type NoteSet = Record<string, Partial<Record<Lang, string>>>

/** 묶음 머리: 모든 언어 파일에서 「## 새로」·「## 고침」 그대로(구조 표시, 기획 12/8). 보이는 이름은 화면이 언어마다 바꿔 그린다 */
export const HEADS: Record<'added' | 'fixed', readonly string[]> = { added: ['새로'], fixed: ['고침'] } // i18n-ok
const part = String.raw`(?:0|[1-9]\d*)`
const versionPattern = String.raw`${part}\.${part}\.${part}(?:\.[1-9]\d*)?`
export const VERSION_RE = new RegExp(`^${versionPattern}$`)
export const FILE_RE = new RegExp(`^(${versionPattern})\\.(${LANGS.join('|')})\\.md$`)

/** 원본을 읽는다. 형식이 틀리면 errors에 줄 번호와 함께 적는다(시험이 errors가 비었는지 본다) */
export function parseNote(src: string): { note: Note; errors: string[] } {
  const note: Note = { added: [], fixed: [] }
  const errors: string[] = []
  let cur: keyof Note | null = null
  const seen: (keyof Note)[] = []
  src.replace(/\r\n?/g, '\n').split('\n').forEach((raw, i) => {
    const line = raw.trimEnd()
    const n = i + 1
    if (!line) return
    const h = line.match(/^## (.+)$/)
    if (h) {
      const k = (Object.keys(HEADS) as (keyof Note)[]).find((x) => HEADS[x].includes(h[1].trim()))
      if (!k) { errors.push(`${n}줄: 모르는 묶음 머리 「${h[1]}」`); cur = null; return } // i18n-ok
      if (seen.includes(k)) errors.push(`${n}줄: 같은 묶음이 두 번`) // i18n-ok
      if (k === 'added' && seen.includes('fixed')) errors.push(`${n}줄: 「새로」는 「고침」보다 앞에`) // i18n-ok
      seen.push(k); cur = k; return
    }
    const it = line.match(/^- (.+)$/)
    if (it && cur) { note[cur].push(it[1].trim()); return }
    errors.push(`${n}줄: 묶음 머리(## )와 항목(- ) 밖의 줄`) // i18n-ok
  })
  if (!seen.length) errors.push('묶음이 없음') // i18n-ok
  for (const k of seen) if (!note[k].length) errors.push(`「${HEADS[k][0]}」 묶음이 비었음`) // i18n-ok
  return { note, errors }
}

/** 판 비교(새 판이 앞) */
export const byNewest = (a: string, b: string) => {
  const x = a.split('.').map(Number), y = b.split('.').map(Number)
  for (let i = 0; i < Math.min(x.length, y.length); i++) if (x[i] !== y[i]) return y[i] - x[i]
  return y.length - x.length
}
export const versions = (set: NoteSet) => Object.keys(set).filter((v) => VERSION_RE.test(v)).sort(byNewest)

/** 보여 줄 언어: 고른 언어 → 한국어 → 영어. 그 판이 없으면 null */
export function pick(set: NoteSet, version: string, lang: string): { lang: Lang; note: Note } | null {
  const v = set[version]
  if (!v) return null
  const want = LANGS.find((l) => l.toLowerCase() === lang.toLowerCase())
  for (const l of [want, 'ko', 'en'] as (Lang | undefined)[]) {
    const src = l && v[l]
    if (src) return { lang: l!, note: parseNote(src).note }
  }
  return null
}

/** 파일 이름·글 목록 → NoteSet(이름이 맞지 않는 파일은 버린다) */
export function collect(files: { name: string; text: string }[]): NoteSet {
  const set: NoteSet = {}
  for (const f of files) {
    const m = f.name.match(FILE_RE)
    if (m) (set[m[1]] ??= {})[m[2] as Lang] = f.text
  }
  return set
}
