// ⌥Space 부르기 창(#/summon, UI 개편 ⑤ 1차, DESIGN 「Mac: ⌥Space 부르기 창」·「구현 세부」)의 화면 밖 규칙.
// 창 틀·전역 단축키·초점·Touch ID는 메뉴바 앱(NSPanel)이 맡고, 이 파일은 줄·키보드·문장만 정한다(node 시험이 읽어서 확장자 없는 import를 두지 않는다)

import { EASY_ENABLED } from './features.ts'

export type SummonMode = 'easy' | 'normal'
export type ReviewKind = 'permission' | 'question' | 'trust' | 'hooks' | 'gate' | 'ask' | 'decide'

/** 확인할 것 줄 하나(두 모드 같은 꼴). 일반은 세션 목록에서, 이지는 GET /api/easy/today review에서 만든다 */
export interface SummonRow {
  key: string
  /** API 경로에 쓰는 세션 id(이지는 today.review[].sessionId, 없으면 ticket) */
  sessionId: string
  kind: ReviewKind
  /** 질문 한 줄(권한은 ③ 한 줄 요약) */
  text: string
  /** 일 이름 */
  task: string
  reqId?: string
  askId?: string
  /** 화면 글로 짐작한 요청(reqId 없음): 서버 answer가 409라 단추 대신 세션을 연다 */
  manual?: boolean
  /** 묶음 결정 메타 「일 {n}개」(· 프로젝트, 항목 프로젝트가 모두 같을 때): 질문 앞에 12 ink-2(DESIGN ui21) */
  meta?: string
}

export const ROWS_MAX = 3
export const PREVIEW_IDLE_MS = 400

/** 모드: 기기마다 rp.mode(easy|normal), 기본 normal. 휴대폰 웹(760px 이하)은 늘 normal(사용자 결정 ④, 부르기 창은 Mac에서만 열리지만 같은 규칙).
 *  이지 스위치(features.ts EASY_ENABLED)가 꺼져 있으면 저장 값과 상관없이 normal(1.4.0, 이지는 1.4.1) */
export function modeOf(saved: string | null, narrow = false, on = EASY_ENABLED): SummonMode {
  return on && !narrow && saved === 'easy' ? 'easy' : 'normal'
}

/** 줄 단추: 권한·폴더 믿기·Codex 훅 → 허용·거절, 질문·고르기 → 답하기, 중대 결정 → Touch ID로 허용 하나 */
export type RowAct = 'allowDeny' | 'answer' | 'touchId'
/** 줄 단추: 권한·폴더 믿기·Codex 훅 → 허용·거절, 질문·고르기 → 답하기, 중대 결정 → Touch ID로 허용 하나.
 *  이지 줄은 API로 바로 답하므로, reqId가 없는 것(폴더 믿기·Codex 훅·화면 짐작 manual)은 서버가 409(화면에서 직접 답)라 「답하기」(세션 열기)로 둔다.
 *  일반 줄은 지금 목록 단추 길(answerAll)이 화면 답까지 다루므로 그대로 */
export function rowAct(k: ReviewKind, o: { easy?: boolean; manual?: boolean; reqId?: string } = {}): RowAct {
  if (k === 'gate') return 'touchId' // 중대 결정만. 비서 결정(decide, railpunch_decide)은 「답하기」(이지 화면 동사 단추, ⌘↵ 없음, DESIGN ui13 ⌥Space 3번 줄)
  if (k === 'permission' || k === 'trust' || k === 'hooks') {
    if (o.easy && (k !== 'permission' || o.manual || !o.reqId)) return 'answer'
    return 'allowDeny'
  }
  return 'answer'
}
/** ⌘↵로 허용할 수 있는 줄(허용·거절 단추가 있는 줄만, 중대 결정은 ⌘↵ 없음) */
export const cmdEnterAllows = (k: ReviewKind, o: Parameters<typeof rowAct>[1] = {}) => rowAct(k, o) === 'allowDeny'

/** 보이는 줄(셋까지)과 넘친 수 */
export function visibleRows<T>(rows: T[]): { shown: T[]; more: number } {
  return { shown: rows.slice(0, ROWS_MAX), more: Math.max(0, rows.length - ROWS_MAX) }
}

// ── 키보드(DESIGN 「구현 세부」 키보드 표) ──
export interface KeyState {
  /** 창 안 이지·일반 전환이 있는 판(이지 모드가 켜진 판, DESIGN-sm2b) */
  canSwitch?: boolean
  /** 고른 확인할 것 줄 번호(-1 = 입력칸) */
  sel: number
  rows: number
  chips: boolean
  /** 입력칸이 비었거나 캐럿이 마지막 줄 끝 */
  caretAtEnd: boolean
  text: string
  /** 이지 모드: ⇥ 고르기가 없으므로 ⇥는 기본 초점 이동(단추로 가는 길) */
  easy?: boolean
}
export type KeyAct =
  | { do: 'send' } | { do: 'select'; sel: number } | { do: 'allow'; row: number }
  | { do: 'chips'; open: boolean } | { do: 'progress' } | { do: 'close' } | { do: 'switch' } | { do: 'none' } | { do: 'pass' }

export interface KeyIn { key: string; shift?: boolean; meta?: boolean; alt?: boolean; composing?: boolean; keyCode?: number }

/** 키 하나 → 할 일. 'pass'는 입력칸에 그대로 맡김(글자·⇧↵ 줄바꿈 등), 'none'은 막고 아무것도 안 함 */
export function keyAct(k: KeyIn, s: KeyState): KeyAct {
  // 한글·일본어 조합 중의 ↵는 조합만 끝낸다(Safari는 조합 끝 ↵에 keyCode 229)
  if (k.composing || k.keyCode === 229) return { do: 'pass' }
  if (k.key === 'Enter' && k.meta) return s.sel >= 0 ? { do: 'allow', row: s.sel } : { do: 'none' }
  if (k.key === 'Enter' && k.shift) return { do: 'pass' }
  if (k.key === 'Enter') return s.text.trim() ? { do: 'send' } : { do: 'none' }
  if (k.key === 'ArrowDown') {
    if (s.sel < 0) return s.rows > 0 && s.caretAtEnd ? { do: 'select', sel: 0 } : { do: 'pass' }
    return { do: 'select', sel: Math.min(s.rows - 1, s.sel + 1) }
  }
  if (k.key === 'ArrowUp') {
    if (s.sel < 0) return { do: 'pass' }
    return { do: 'select', sel: s.sel - 1 } // 맨 위 줄에서 ↑면 -1(입력칸)
  }
  if (k.key === 'Tab' && !k.shift) return s.easy ? { do: 'pass' } : { do: 'chips', open: !s.chips }
  if ((k.key === 'k' || k.key === 'K') && k.meta) return { do: 'progress' }
  // 한글 자판은 ⌘ 조합 key가 「ㄷ」일 수 있어 keyCode 69도 받는다(검토 nit)
  if ((k.key === 'e' || k.key === 'E' || k.keyCode === 69) && k.meta && !k.shift && !k.alt) return s.canSwitch ? { do: 'switch' } : { do: 'pass' } // ⌘E 창 안 이지·일반(DESIGN-sm2b), 입력칸의 「선택 영역으로 찾기」보다 먼저
  if ((k.key === 'w' || k.key === 'W') && k.meta) return { do: 'close' }
  if (k.key === ' ' && k.alt) return { do: 'close' }
  if (k.key === 'Escape') {
    if (s.chips) return { do: 'chips', open: false }
    if (s.sel >= 0) return { do: 'select', sel: -1 }
    return { do: 'close' }
  }
  return { do: 'pass' }
}

/** 답한 줄이 사라진 뒤 고름: 다음 줄을 저절로 고르지 않는다(⌘↵ 연타로 둘을 허용하지 않게) */
export const selAfterAnswer = (): number => -1

// ── 창 안 이지·일반 전환(DESIGN-sm2b): 이 창의 꼴·받는 곳만, 기기마다 기억(rp.summonMode), 처음엔 앱 모드 ──
export const SUMMON_MODE_KEY = 'rp.summonMode'
/** 기억한 값이 있으면 그것, 없거나 모르는 값이면 앱 모드. 이지 모드가 꺼진 판은 늘 앱 모드(일반) */
export function summonModeOf(saved: string | null, app: SummonMode, enabled: boolean): SummonMode {
  if (!enabled) return app
  return saved === 'easy' || saved === 'normal' ? saved : app
}

// ── 미리보기 줄(E3 POST /api/dispatch/preview) ──
/** reason.code: hint = 글에서 프로젝트를 찾음, default = 단서가 없어 기본 프로젝트를 넣었을 뿐(확정 아님, 검토). 옛 서버는 reason 없음 */
export interface PreviewOut { project?: string; projectName?: string; agent?: 'claude' | 'codex'; reviewer?: 'claude' | 'codex' | ''; mac?: string | null; reason?: { code?: string } }
// 문구 틀의 {agent}·{reviewer} 뒤 조사(ko 「로」·「가」)는 고정이다. 값이 Claude·Codex 둘뿐이고 둘 다 받침이 없어서(검토, 12/12). 에이전트가 늘면 틀을 다시 정한다
export const AGENT_NAME = { claude: 'Claude', codex: 'Codex' } as const

/** 미리보기 문장 조각: 문구 틀({project}·{agent}·{reviewer})을 나눠 에이전트 이름만 굵게. 틀은 i18n summon.previewStart/previewReview */
export type Part = { text: string; strong?: boolean }
/** autoPlace: reason.code가 default일 때 프로젝트 이름 대신 넣을 말(이지 「비서가 고르는 곳」·일반 「알아서 고르는 곳」, summon.previewAuto*) */
export function previewParts(p: PreviewOut, tmpl: { start: string; review: string }, autoPlace?: string): Part[] | null {
  if (!p.agent || !(p.projectName || p.project)) return null
  const auto = p.reason?.code === 'default' && !!autoPlace
  const vals: Record<string, Part> = {
    project: { text: auto ? autoPlace! : p.projectName || p.project || '' },
    agent: { text: AGENT_NAME[p.agent], strong: true },
    reviewer: { text: p.reviewer ? AGENT_NAME[p.reviewer] : '', strong: true },
  }
  const t = p.reviewer ? tmpl.review : tmpl.start
  const out: Part[] = []
  let last = 0
  for (const m of t.matchAll(/\{(project|agent|reviewer)\}/g)) {
    if (m.index! > last) out.push({ text: t.slice(last, m.index) })
    out.push(vals[m[1]])
    last = m.index! + m[0].length
  }
  if (last < t.length) out.push({ text: t.slice(last) })
  return out
}

// ── 진행 줄 ──
/** 「일하는 중 4 · A, B, 그 밖에 2」: 이름은 둘까지 */
export function progressLine(n: number, names: string[], tr: { working: (n: number) => string; more: (n: number) => string; sep?: string }): string | null {
  if (n <= 0) return null
  const shown = names.filter(Boolean).slice(0, 2)
  const rest = n - shown.length
  const tail = [...shown, ...(rest > 0 && shown.length ? [tr.more(rest)] : [])].join(tr.sep ?? ', ') // 이음표는 언어마다(ja 「、」·zh 「，」, summon.listSep)
  return tail ? `${tr.working(n)} · ${tail}` : tr.working(n)
}

// ── 서버가 거절한 까닭(409·429 등): 자주 나오는 code만 웹 문구로(서버 글은 한국어 고정), 모르는 code는 서버 글 그대로 ──
export type ErrKey = 'busy' | 'noAgent' | 'startFailed' | 'badText' | 'decidePending' | 'answered' | 'stale' | 'license'
const ERR_CODE: Record<string, ErrKey> = { busy: 'busy', 'no-agent': 'noAgent', 'start-failed': 'startFailed', 'bad-text': 'badText', 'decide-pending': 'decidePending', answered: 'answered', license: 'license' }
/** ApiError(status·reason) → 문구 키 끝(summon.err.<키>). 코드 없는 409는 hooks.go answer의 「이미 지나간 요청이거나 화면에서 직접 답해야 하는 요청」 */
export function errKey(status: number, reason?: string): ErrKey | null {
  if (reason && ERR_CODE[reason]) return ERR_CODE[reason]
  if (status === 409 && !reason) return 'stale'
  if (status === 402) return 'license'
  return null
}

// ── 예시 줄(E3 GET /api/easy/examples): 이지 모드, 입력칸이 비고 확인할 것·진행이 없을 때 셋까지. 누르면 입력칸에 들어감 ──
export interface Example { kind: 'fix' | 'review' | 'summary'; project?: string; projectName?: string }
export const EXAMPLES_MAX = 3
/** 예시 문장: 서버 예시는 종류별 틀(easy.example.<kind>, 이름 뒤에는 받침과 상관없는 「에서」만)에 이름을, 비면 고정 문장 셋(easy.example.fixed1~3) */
export function exampleLines(list: Example[] | null | undefined, tr: { kind: (k: Example['kind'], project: string) => string; fixed: string[] }): string[] {
  const got = (list ?? []).filter((e) => (e.kind === 'fix' || e.kind === 'review' || e.kind === 'summary') && (e.projectName || e.project)).slice(0, EXAMPLES_MAX)
  return got.length ? got.map((e) => tr.kind(e.kind, e.projectName || e.project || '')) : tr.fixed.slice(0, EXAMPLES_MAX)
}

// ── 메뉴바 앱과 주고받는 말(appBridge railpunch, 앱 12/20 구현과 같은 약속) ──
// 웹 → 앱: {type:'summonClose'} 창 닫기 · {type:'summonSize', height} 보이는 높이(px, 앱이 화면 60%에서 자름)
//          {type:'summonProgress', mode} ⌘K 진행 보기(이지 → Mac 이지 화면, 일반 → 대시보드)
//          {type:'summonOpen', id, mode} 질문 「답하기」(일반 → 그 세션 창, 이지 → 승인 시트 꼴 창)
//          {type:'summonDecide', id} 중대 결정 「Touch ID로 허용」(Touch ID는 앱이)
//          {type:'summonSent', mode} 보냄(앱이 창을 닫고 메뉴바 아이콘을 한 번 「일하는 중」으로)
// 앱 → 웹: window.rpSummon.shown() 패널이 보일 때(초점을 입력칸에, 고름 풀기, 확인할 것·진행 새로 읽기)
export const SUMMON_HASH = '#/summon'
export const wantsSummon = (hash: string) => hash === SUMMON_HASH || hash.startsWith(`${SUMMON_HASH}?`)
