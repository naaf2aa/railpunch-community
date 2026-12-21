// 세션 질문 카드(railpunch_ask, 1.2.0, DESIGN 「세션 질문 카드 railpunch_ask」·설계 문서).
// 화면·i18n과 무관한 순수 함수. node 시험(scripts/askCard.test.ts)이 읽는다.

/** 서버 세션 줄의 열린 질문 */
export interface SessionAsk { id: string; question: string; options?: string[]; detail?: string; at?: string }

/** 답 본문: 고른 번호(0부터)·글 답(2000자까지)·답 없이 닫기 */
export interface AskBody { choice?: number; text?: string; dismiss?: boolean; items?: string[]; /** 프로젝트 고르기 새 프로젝트 줄에서 고친 이름(서버 검토) */ name?: string } // items: 묶음 결정에서 고른 티켓(빼면 전부)

export const ASK_MAX = 2000
export const ASK_COUNT_FROM = 1800

/** 목록 카드 빠른 답 줄: 고르기가 2개 이하이고 각 20자 안이면 그 단추들, 아니면 「답하기」 하나 */
export function quickAsk(a: SessionAsk): { kind: 'buttons'; options: string[] } | { kind: 'open' } {
  const o = a.options ?? []
  return o.length > 0 && o.length <= 2 && o.every((x) => [...x].length <= 20) ? { kind: 'buttons', options: o } : { kind: 'open' }
}

/** 목록 카드 onAnswer로 넘기는 선택지 id: 'ask:<n>' 고르기 · 'ask:open' 세션 화면 자유 답 칸으로 */
export const askOptionId = (n: number | 'open') => `ask:${n}`
export function parseAskOption(id: string): number | 'open' | null {
  if (!id.startsWith('ask:')) return null
  const v = id.slice(4)
  if (v === 'open') return 'open'
  return /^\d+$/.test(v) ? Number(v) : null
}

export type AskFail = { kind: 'stale'; ask: SessionAsk | null } | { kind: 'noAsk' } | { kind: 'ended' } | { kind: 'other'; msg: string }

/** 답하기 실패 가르기: 409 stale(지금 질문 또는 null), 404 no-ask·ended */
export function askFail(e: { status?: number; message?: string; data?: Record<string, unknown> }): AskFail {
  const d = e.data ?? {}
  const code = typeof d.code === 'string' ? d.code : ''
  if (code === 'stale' || e.status === 409) {
    const a = d.ask as SessionAsk | null | undefined
    return { kind: 'stale', ask: a && typeof a === 'object' && typeof a.id === 'string' ? a : null }
  }
  if (code === 'no-ask') return { kind: 'noAsk' }
  if (code === 'ended') return { kind: 'ended' }
  return { kind: 'other', msg: e.message ?? '' }
}

/** 「줄에 섬」 상자: 서버가 건 답 글(「[사람 → 답] ask-… 「…」\n고름: …\n덧붙임: …」)이면 보일 한 줄 거리.
 *  dismiss면 'dismiss', 답 글이 아니면 null. 글 답은 앞 40자 */
export function holdAnswer(text: string): { kind: 'answer'; text: string } | { kind: 'dismiss' } | null {
  const lines = text.replace(/\r/g, '').split('\n')
  if (!/^\[사람 → 답\]/.test(lines[0] ?? '')) return null // i18n-ok 서버가 넣는 표식(검토 4절)
  // 서버는 「고름: 2. 아니오」처럼 번호를 붙인다(ask.go askAnswerText). 상자에는 번호를 떼고 보인다
  const pick = lines.find((l) => l.startsWith('고름: '))?.slice(4).trim().replace(/^\d+\.\s*/, '') // i18n-ok 서버가 넣는 표식(검토 4절)
  const add = lines.find((l) => l.startsWith('덧붙임: '))?.slice(5).trim() // i18n-ok 서버가 넣는 표식(검토 4절)
  if (!pick && !add) return lines.some((l) => l.startsWith('답 없이 닫았습니다')) ? { kind: 'dismiss' } : { kind: 'answer', text: '' } // i18n-ok 서버가 넣는 표식(ask.go:173)
  const s = pick || add!
  const cut = [...s].length > 40 ? `${[...s].slice(0, 40).join('')}…` : s
  return { kind: 'answer', text: cut }
}

/** 질문이 바뀌었나(카드가 들고 있던 id와 지금 ask id) */
export const askChanged = (held: string | null, now: SessionAsk | undefined) => !!held && !!now && held !== now.id

/** 질문이 바뀐 직후 잠금(검토·기획): 마우스뿐 아니라 키보드(Space·Enter·↵)도 막도록 보내는 함수가 이 시각을 본다 */
export const ASK_LOCK_MS = 600
export const askLocked = (now: number, until: number) => now < until
