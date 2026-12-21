// 웹 노트 본문 고치기(1.2.0 ①, DESIGN 「웹 노트 본문 고치기」): 화면·i18n과 무관한 순수 함수. node 시험(scripts/wikiEdit.test.ts)이 읽는다.

/** 서버 GET 본문은 머리말(--- … ---)까지 든 파일 전체. 편집기에는 머리말을 뗀 글만 넣는다(PUT에 머리말이 있으면 400 front-matter) */
export function stripFront(body: string): string {
  const src = body.replace(/\r/g, '')
  if (!src.startsWith('---\n')) return src
  const end = src.indexOf('\n---', 4)
  if (end < 0) return src
  return src.slice(end + 4).replace(/^\n+/, '') // 머리말 뒤 빈 줄은 떼고(서버가 다시 붙인다)
}

export type EditFail =
  | { kind: 'conflict'; rev: string; by: string; body: string }
  | { kind: 'noKey' }
  | { kind: 'offline' }
  | { kind: 'tooBig' }
  | { kind: 'other'; msg: string }

/** 저장 실패를 가른다. e는 ApiError 모양 {status, data}(code는 data.code에: reason이 있으면 ApiError.reason은 reason을 쥔다) */
export function editFail(e: { status?: number; message?: string; data?: Record<string, unknown> }): EditFail {
  const d = e.data ?? {}
  const code = typeof d.code === 'string' ? d.code : ''
  const s = (v: unknown) => (typeof v === 'string' ? v : '')
  if (e.status === 409 || code === 'conflict') return { kind: 'conflict', rev: s(d.rev), by: s(d.by), body: s(d.body) }
  if (code === 'no-key') return { kind: 'noKey' }
  if (e.status === 503 || code === 'offline') return { kind: 'offline' }
  if (e.status === 413 || code === 'too-big') return { kind: 'tooBig' }
  return { kind: 'other', msg: e.message ?? '' }
}

/** 충돌 띠의 <누가>: 세션 번호면 「R-03 세션」, 사람 이름이면 그 이름, 나 자신·빈 값이면 「다른 창」(서버는 창을 가리지 못한다) */
export function whoChanged(by: string, me: string): { kind: 'session' | 'person' | 'window'; name: string } {
  const b = by.trim().replace(/\s*세션$/, '') // 위키 author는 「R-09-R36 세션」 꼴
  if (!b || b === me) return { kind: 'window', name: '' }
  if (/^[A-Za-z가-힣]{1,4}-\d+(-[A-Za-z]*\d+)*$/.test(b)) return { kind: 'session', name: b }
  return { kind: 'person', name: b }
}

/** 「고치기」를 켤 수 있나: 서버가 rev를 주지 않으면(옛 판·rev 모르는 주인) 덧붙이기 PUT이 본문 전체를 한 번 더 붙이므로 끈다 */
export function editBlock(n: { rev?: string; pii?: string; body?: string }): '' | 'noServer' | 'noKey' {
  if (n.pii && n.body == null) return 'noKey'
  return n.rev ? '' : 'noServer'
}

/** 고치던 글을 노트별로 sessionStorage에(탭·보기를 바꾸거나 새로 고쳐도 되살린다) */
export interface Draft { text: string; base: string; /** 마지막으로 고친 때(ISO) */ at?: string }
type Store = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>
const dkey = (project: string, title: string) => `rp.wedit:${project}\u0000${title}`
export function loadDraft(s: Store, project: string, title: string): Draft | null {
  try {
    const v = JSON.parse(s.getItem(dkey(project, title)) ?? 'null') as Partial<Draft> | null
    return v && typeof v.text === 'string' && typeof v.base === 'string' ? { text: v.text, base: v.base, ...(typeof v.at === 'string' ? { at: v.at } : {}) } : null
  } catch { return null }
}
/** 등급(봉인) 노트는 평문이 브라우저에 남지 않게 저장하지 않는다(sealed면 지우기만) */
export function saveDraft(s: Store, project: string, title: string, d: Draft | null, sealed = false) {
  if (sealed) d = null
  try { if (d) s.setItem(dkey(project, title), JSON.stringify(d)); else s.removeItem(dkey(project, title)) } catch { /* 저장소 없음: 이번만 */ }
}

/** 되살리기 띠의 시각 「12/8 23:51」(이 기기 시간대) */
export function draftAt(iso?: string): string {
  const d = iso ? new Date(iso) : null
  if (!d || isNaN(d.getTime())) return ''
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getMonth() + 1}/${d.getDate()} ${p(d.getHours())}:${p(d.getMinutes())}`
}

/** [이어 고치기] 때 그사이 노트가 바뀌었나(남긴 base와 지금 rev가 다름) */
export const draftStale = (d: Draft, rev?: string) => !!rev && !!d.base && d.base !== rev
