// Mac 이지 화면(#/ 이지 모드, UI 개편 ⑤ 12/20) 규칙: 순수 함수만(시험이 import, 확장자 없는 import 금지).
// 설계: DESIGN 「Mac·iPad 이지 화면」·「② 대화」·「차장 캐릭터 자리」. 서버: GET /api/easy/assistant·today, POST /api/easy/message.

import { EASY_ENABLED } from './features.ts'

/** 차장 표정(파일 이름 낱말, DESIGN ⑥ 표정 일곱) */
export type Face = 'base' | 'listen' | 'work' | 'ask' | 'done' | 'handoff' | 'rest'
/** 판(펜 선 차장, DESIGN 「차장 크기·판」 1.4.1): s 상반신 36×32(비서 말 32 자리) · m 상반신 72×64(아침 브리핑 64 자리) · l 온몸 120×150(빈 화면). 모두 정면 */
export type Plate = 's' | 'm' | 'l'
/** 판마다 그림 칸(pt): 상반신은 9:8(자리 크기는 높이로 잼), 온몸은 120 너비 */
export const PLATE_BOX: Record<Plate, { w: number; h: number }> = { s: { w: 36, h: 32 }, m: { w: 72, h: 64 }, l: { w: 120, h: 150 } }
/** 움직임 그림(APNG, 한 번만 재생)이 있는 판. s는 멈춘 그림만(DESIGN 「32 자리는 정지 그림만」) */
export const hasMotion = (plate: Plate) => plate !== 's'
/** 표정마다 동작 길이(ms, 12장/초). brand 빌드가 뽑는 web/public/character/pen/timing.json과 같아야 한다(시험) */
export const MOTION_MS: Record<Face, number> = { base: 833, listen: 667, work: 833, ask: 667, done: 750, handoff: 750, rest: 917 }
/** 그림 길(brand/character-pen.mjs가 뽑음): 멈춘 그림 /character/pen/chajang-<표정>-front-<판>[-dark]@<1|2>x.png,
 *  움직임 …@2x.apng(l·m, 2x만). 움직임 마지막 장 = 같은 표정 @2x 멈춘 그림(픽셀까지 같음, @1x는 따로 그려 다름) */
/** 숨쉬기 반복 장 한 바퀴(timing.json breathe: 39장 12장/초, 되풀이). 일하는 중에만, 멈출 때는 바퀴 끝(첫 장 = 멈춘 그림)에서 바꿔 끼운다 */
export const BREATHE_MS = 3250
export function charSrc(face: Face, plate: Plate, dark: boolean, kind: 'still' | 'motion' | 'breathe' = 'still', scale: 1 | 2 = 1): string {
  if (kind === 'breathe' && hasMotion(plate)) return `/character/pen/chajang-${face}-breathe-front-${plate}${dark ? '-dark' : ''}@2x.apng`
  const base = `/character/pen/chajang-${face}-front-${plate}${dark ? '-dark' : ''}`
  return kind === 'motion' && hasMotion(plate) ? `${base}@2x.apng` : `${base}@${kind === 'motion' ? 2 : scale}x.png`
}

/** 표정 고르기(DESIGN ⑥ 표, 위에서부터 맞는 첫 줄). 넘겨받음은 서버 기록이 없어 1차에서 건너뛴다(결정 표 ④) */
export function pickFace(s: { ask?: number; typing?: boolean; doneRecent?: boolean; working?: number; rest?: boolean }): Face {
  if ((s.ask ?? 0) > 0) return 'ask'
  if (s.typing) return 'listen'
  if (s.doneRecent) return 'done'
  if ((s.working ?? 0) > 0) return 'work'
  if (s.rest) return 'rest'
  return 'base'
}
/** 끝남 표정 창: 화면을 연 동안 끝난 지 10초 안 */
export const DONE_FACE_MS = 10_000

/** GET /api/easy/assistant 대화 한 줄 */
export interface EasyItem { seq: number; at?: string; role: 'user' | 'assistant' | 'card' | 'review' | 'system' | string; text?: string; ticket?: string; decide?: string; code?: string; by?: string; /** resume: 이어서 하는 대화 id(저장소) */ chat?: string; /** assistant: 말 속 파일 결과물(경로 글 대신 결과물 줄, DESIGN 「열기」) */ outputs?: EasyOut[]; /** system agent-switch(E4) */ from?: string; to?: string; why?: string }
export interface EasyLine { agent?: string; text: string; done?: boolean }
export interface EasyStatus { title?: string; steps?: string[]; step?: number; lines?: EasyLine[]; summary?: string }
/** 카드 화면 꼴(서버 easyCardView) */
export interface EasyCardView {
  ticket: string; project?: string; agent: string; title: string
  state: 'queued' | 'working' | 'waiting' | 'done' | 'stopped' | 'failed' | string
  line?: EasyLine; code?: string; status?: EasyStatus; summary?: string; ahead?: number; createdAt?: string; doneAt?: string; waiting?: string
  /** 차장이 맡기지 않고 직접 하는 일(DESIGN 「직접 하는 일」, 서버 검토) */
  direct?: boolean
  /** direct: 자세히 보기가 가리킬 세션(비서 세션 id, ticket은 <비서id>~<hex>) */
  session?: string
  /** 세션이 보관함(이지 「저장소」)에 있음(1.4.1 자동 보관): 자세히 보기는 보관함 항목(id=ticket)으로 */
  shelved?: boolean
  /** 이 일을 하는 작업 세션 수(카드 자신 포함, 직접 카드는 1, 서버 검토): 2 이상이면 「자세히 보기」가 작업 세션 목록(DESIGN 「작업 세션」 목록) */
  workers?: number
  /** 첫 일꾼(이 카드 세션)의 역할 이름 */
  role?: string
  /** 일하는 중: 서버가 채운 진행 줄(마지막 도구 종류·할 일 진척, 1.4.1.1 S1 easy_progress.go). 모델 호출 없이 몇 분씩 말 없는 틈을 메운다 */
  act?: EasyAct
}
export interface EasyAct { kind: 'web' | 'read' | 'write' | 'run' | 'agent' | 'tool' | string; at: string; done?: number; total?: number }

/** 진행 줄 한 줄: 「웹에서 찾는 중 · 할 일 1/2 · 3분」. 일하는 중이 아니거나 진행 줄이 없으면 빈 글. 모르는 종류는 「도구 쓰는 중」 */
export function actLine(c: Pick<EasyCardView, 'state' | 'act' | 'createdAt'>, w: { kind: (k: string) => string; todo: (done: number, total: number) => string; since: (ms: number) => string }): string {
  const a = c.act
  if (c.state !== 'working' || !a?.kind) return ''
  const parts = [w.kind(a.kind)]
  if ((a.total ?? 0) > 0) parts.push(w.todo(a.done ?? 0, a.total!))
  const t = Date.parse(c.createdAt ?? '')
  if (Number.isFinite(t)) parts.push(w.since(t))
  return parts.filter(Boolean).join(' · ')
}
export interface EasyAction { id: string; label: string }
/** 비서 결정(서버 easyAsk, E2) */
export interface EasyDecision { id: string; question: string; detail?: string; facts?: { where?: string; who?: string; undo?: string }; actions: EasyAction[]; primary: string; ticket?: string; state: string; choice?: string; files?: string[]; items?: EasyBatchItem[] }
/** 묶음 결정 항목(서버 easyAskItem, 계약 「계획/묶음 결정 API 계약」): closed는 보여 줄 때 계산, result·why는 답한 뒤 */
export interface EasyBatchItem { ticket: string; title?: string; files?: string[]; undo?: string; closed?: boolean; result?: string; why?: string }
export type BatchResult = { ticket: string; result: 'chosen' | 'skipped' | 'blocked' | string; why?: 'gate' | 'gone' | string }
export interface EasyChat { /** 카드 모습 순번(서버 1.4.1.1 S1): 다음 이어 읽기에 crev·cepoch로 실으면 그 뒤 바뀐 카드만 온다 */ crev?: number; cepoch?: string; debate?: boolean; /** Mac이 아닌 짝 기기가 하나라도 있나(서버 검토, 1.4.1 QR 카드 「연결됐습니다」) */ paired?: boolean; items: EasyItem[]; cards: Record<string, EasyCardView>; decisions?: Record<string, EasyDecision>; agent?: string; seq: number; assistant: { id: string; agent: string; state: string; typing?: boolean; waiting?: string; /** "wrapping": 맡긴 일이 모두 끝나 최종 대답을 쓰는 중(서버 검토, 1.4.1 ③) */ phase?: string } | null; macs?: { others: number }; usage?: EasyUsageIn[]
  /** 「대화가 끝난 것 같음」이면 그 차장 마지막 말의 seq, 아니면 0(서버 easySettledLocked, 1.4.1) */
  settled?: number
  /** settled일 때만 차장이 고른 추천 행동 2~3개(서버 검토, 1.4.1 ④-2). 누르면 그 글을 내 말로 보냄 */
  suggest?: string[]
  /** settled일 때 검토 맡기기 대상(서버 검토): 누르면 서버가 이 에이전트에게 이 카드 검토를 맡김 */
  review?: { agent: string; card: string } }

/** ?after=로 이어 받은 줄을 붙인다(같은 seq는 한 번, 카드·결정은 새 값으로) */
export function mergeChat(prev: EasyChat | null, next: EasyChat): EasyChat {
  if (!prev) return { ...next, items: fromChatStart(next.items) }
  const seen = new Set(prev.items.map((i) => i.seq))
  const items = prev.items.concat(next.items.filter((i) => !seen.has(i.seq))).sort((a, b) => a.seq - b.seq)
  const kept = fromChatStart(items)
  let cards = { ...prev.cards, ...next.cards }
  if (kept.length < items.length) { // 새 대화 경계를 받음: 경계 앞 카드는 버린다(옛 직접 카드가 「일하는 중」으로 남지 않게, 감사 9KEO ⑦)
    const live = new Set(kept.filter((i) => i.ticket).map((i) => i.ticket as string))
    cards = Object.fromEntries(Object.entries(cards).filter(([t]) => live.has(t)))
  }
  return { ...next, items: kept, cards, decisions: { ...prev.decisions, ...next.decisions }, seq: Math.max(prev.seq, next.seq) }
}

// ── 새 대화(1.4.1, 서버 POST /api/easy/new) ──
/** 새 대화 경계 줄(서버 system new-chat). 받으면 그 앞 말은 화면에서 비운다 */
export const isNewChat = (it: Pick<EasyItem, 'role' | 'code'>) => it.role === 'system' && (it.code === 'new-chat' || it.code === 'resume') // resume: 저장소 「이 대화 이어서 하기」 경계(서버 easy_store.go)
/** 마지막 새 대화 경계(경계 줄 포함)부터 */
export function fromChatStart(items: EasyItem[]): EasyItem[] {
  for (let i = items.length - 1; i >= 0; i--) if (isNewChat(items[i])) return i === 0 ? items : items.slice(i)
  return items
}
/** 「새 대화」를 누를 때 확인을 물을지: 지금 대화에 내 말이 하나라도 있으면(DESIGN: 내 말 없는 대화는 묻지 않음) */
export const askBeforeNew = (items: Pick<EasyItem, 'role'>[]) => items.some((i) => i.role === 'user')
/** 새 대화를 열고 차장이 아직 말하지 않음(첫 인사 줄에 차장을 둠, 말이 오면 맨 아래 말로 옮겨 감) */
export const freshChat = (items: Pick<EasyItem, 'role' | 'code'>[]) => items.length > 0 && isNewChat(items[0]) && !items.some((i) => i.role === 'assistant')
/** 끝남 두 단추(「이어서 질문하기」·「새로운 질문하기」)를 보일지: 서버 settled가 맨 아래 차장 말이고, 그 seq를 아직 넘기지 않았고(쳤거나 눌렀음), 입력칸이 비었을 때 */
export function showSettled(settled: number | undefined, lastSay: number, dismissed: number, typing: boolean): boolean {
  return !!settled && settled > 0 && settled === lastSay && settled !== dismissed && !typing
}
/** 「결과를 정리하는 중」(1.4.1 ③)을 보일 카드: 이 대화의 끝난 카드 가운데 차장 마지막 말 뒤에 끝난 것. 시각을 모르면 마지막 끝난 카드 하나 */
export function wrapTickets(items: Pick<EasyItem, 'role' | 'ticket' | 'at'>[], cards: Record<string, Pick<EasyCardView, 'state' | 'doneAt'>>): string[] {
  const sayAt = Date.parse(items.reduce((at, it) => (it.role === 'assistant' ? it.at ?? '' : at), ''))
  const done = items.filter((it) => it.role === 'card' && it.ticket && cards[it.ticket]?.state === 'done').map((it) => it.ticket!)
  const after = Number.isFinite(sayAt) ? done.filter((t) => Date.parse(cards[t].doneAt ?? '') > sayAt) : []
  return after.length ? after : done.slice(-1)
}
/** 「{다른 에이전트}에게 검토 맡기기」 칩 이름(1.4.1 ④-2): 서버가 실제로 맡길 에이전트(settled 응답 review.agent, 검토 easyReviewAsk와 같은 고르기). 없으면 ''(칩 없음, 화면이 짐작하지 않음) */
export function reviewAgent(r?: { agent?: string } | null): 'claude' | 'codex' | '' {
  return r?.agent === 'claude' || r?.agent === 'codex' ? r.agent : ''
}
/** 추천 칩 글: 빈 글·같은 글을 빼고 셋까지, 한 칩 20자 안(넘으면 말줄임, DESIGN ④-2) */
export function suggestChips(s?: string[]): { text: string; label: string }[] {
  const out: string[] = []
  for (const x of s ?? []) { const t = x.trim(); if (t && !out.includes(t)) out.push(t) }
  return out.slice(0, 3).map((t) => ({ text: t, label: Array.from(t).length > 20 ? Array.from(t).slice(0, 19).join('') + '…' : t })) // 보내는 글은 줄이지 않음
}
/** 대화 칸 차장 자리(한 화면에 하나, DESIGN 「차장 캐릭터 자리」 1.4.1): 아침 브리핑(오른쪽) > 끝남 단추 옆 > 맨 아래 말 > 빈 화면 > 새 대화 첫 인사 */
export type ChatSpot = 'none' | 'end' | 'say' | 'empty' | 'fresh'
export function chatSpot(o: { briefShown: boolean; settled: boolean; lastSay: number; empty: boolean; fresh: boolean }): ChatSpot {
  if (o.briefShown) return 'none'
  if (o.settled) return 'end'
  if (o.lastSay >= 0) return 'say'
  if (o.empty) return 'empty'
  return o.fresh ? 'fresh' : 'none'
}

/** 카드 상태 아이콘: 일하는 중 running · 답 기다림 needs · 줄 섬 queued · 끝남 done · 멈춤·실패 idle */
export function cardStatus(c: Pick<EasyCardView, 'state'>): 'running' | 'needs' | 'queued' | 'done' | 'idle' {
  return c.state === 'working' ? 'running' : c.state === 'waiting' ? 'needs' : c.state === 'queued' ? 'queued' : c.state === 'done' ? 'done' : 'idle'
}

export type CardWords = { working: (agent: string) => string; waiting: (agent: string) => string; queuedAhead: (n: number) => string; queuedSoon: string; done: string; failed: string; stopped: string }
export const AGENT_NAME = (a?: string) => (a === 'codex' ? 'Codex' : a === 'claude' ? 'Claude' : '')

/** 카드 줄 글(검토와 같은 표): 비서가 쓴 줄이 있으면 그 글, 없으면 code·state를 언어별 문장으로 */
export function cardLines(c: EasyCardView, w: CardWords): EasyLine[] {
  if (c.status?.lines?.length) return c.status.lines
  const a = AGENT_NAME(c.line?.agent ?? c.agent)
  const code = c.code || c.state
  if (code === 'working') return [{ text: w.working(a) }]
  if (code === 'waiting') return [{ text: w.waiting(a) }]
  if (code === 'queued') return [{ text: (c.ahead ?? 0) > 0 ? w.queuedAhead(c.ahead!) : w.queuedSoon }]
  if (code === 'done') return [{ text: c.summary || w.done, done: true }]
  if (c.state === 'failed') return [{ text: w.failed }]
  return [{ text: w.stopped }]
}
/** 오른쪽 「일하는 중」 줄의 한 줄(첫 줄만, 줄에 agent가 있으면 「Codex 읽기 전용으로 검토 중」처럼 앞에) */
export function cardSay(c: EasyCardView, w: CardWords): string {
  const ln = cardLines(c, w)[0]
  return ln.agent && c.status?.lines?.length ? `${AGENT_NAME(ln.agent) || ln.agent} · ${ln.text}` : ln.text // 카드 줄과 같은 「Claude · …」
}

/** 단계 막대: 칸 2~4개, 끝난 칸 · 지금 칸 · 남은 칸. 서버가 칸을 안 주면 없음(퍼센트 없음) */
export function steps(s?: EasyStatus): { names: string[]; now: number } | null {
  const names = (s?.steps ?? []).filter(Boolean)
  if (names.length < 2) return null
  return { names: names.slice(0, 4), now: Math.max(0, Math.min(s?.step ?? 0, Math.min(names.length, 4) - 1)) }
}

export type HeadWords = { one: string; many: (n: number) => string; rest: (n: number) => string; working: (n: number) => string; done: (n: number) => string; none: string; sep: string }
/** 머리 문장의 「하고 있는」 수: 답을 기다리는 카드는 확인할 것이라 빼고 센다(검토, 일하는 중 묶음에는 그대로 둠) */
export const busyCount = (cards: Pick<EasyCardView, 'state'>[]) => cards.filter((c) => c.state !== 'waiting').length
/** 오른쪽 위 한 문장: 「하나만 확인해 주세요 · 나머지 2개는 하고 있습니다」 */
export function headLine(n: { review: number; working: number; done: number }, w: HeadWords): string {
  if (n.review > 0) {
    const a = n.review === 1 ? w.one : w.many(n.review)
    return n.working > 0 ? `${a}${w.sep}${w.rest(n.working)}` : a
  }
  if (n.working > 0) return w.working(n.working)
  if (n.done > 0) return w.done(n.done)
  return w.none
}

/** 「그 밖에 2 · 차례를 기다림 1 · 오늘 끝난 일 3」(0인 칸은 뺌, 모두 0이면 빈 글) */
export function restLine(n: { more: number; queued: number; done: number }, w: { more: (n: number) => string; queued: (n: number) => string; done: (n: number) => string; sep: string }): string {
  return [n.more > 0 && w.more(n.more), n.queued > 0 && w.queued(n.queued), n.done > 0 && w.done(n.done)].filter(Boolean).join(w.sep)
}
/** 오른쪽 「일하는 중」 묶음에 보이는 줄 수(넘으면 「그 밖에 N」) */
export const WORKING_SHOWN = 5

/** 비서 결정 단추(검토 12/12): 주(primary)가 왼쪽, 나머지는 보조로 같은 폭. 셋을 넘으면 앞 둘만 두고 「답하기」 */
export function decideButtons(d: Pick<EasyDecision, 'actions' | 'primary'>): { buttons: (EasyAction & { index: number; primary: boolean })[]; more: boolean } {
  const all = d.actions.map((a, index) => ({ ...a, index, primary: a.id === d.primary }))
  const ordered = all.filter((a) => a.primary).concat(all.filter((a) => !a.primary))
  return ordered.length > 3 ? { buttons: ordered.slice(0, 2), more: true } : { buttons: ordered, more: false }
}

/** 확인할 것 줄 단추: 권한(reqId, 화면 짐작 아님) 허용·거절 · 비서 결정 동사 단추 · 중대 결정 Touch ID · 그 밖 답하기(세션 열기) */
export type ReviewAct = 'allowDeny' | 'decide' | 'touchId' | 'answer'
export function reviewAct(r: { kind: string; reqId?: string; manual?: boolean; decision?: unknown }): ReviewAct {
  if (r.kind === 'gate') return 'touchId'
  if (r.kind === 'decide') return r.decision ? 'decide' : 'answer'
  if (r.kind === 'permission' && r.reqId && !r.manual) return 'allowDeny'
  return 'answer'
}

/** 비서 말의 굵은 글(**…**)만 나눈다(굵은 글은 Claude·Codex·프로젝트 이름만, 그 밖 마크다운은 글 그대로) */
/** 글 속 링크를 조각으로(차장 말, 1.4.1 결함 ② 「결과물이 링크로 안 나옴」): 마크다운 「[제목](주소)」는 제목 글자로, 맨 주소는 그대로.
 *  끝의 문장 부호·닫는 괄호는 주소에서 뺀다 */
export function linkParts(t: string): { text: string; url?: string }[] {
  const out: { text: string; url?: string }[] = []
  const re = /\[([^\]\n]+)\]\((https?:\/\/[^)\s]+)\)|https?:\/\/[^\s<>"'「」『』（）]+/g
  let at = 0
  for (let m = re.exec(t); m; m = re.exec(t)) {
    if (m[1] && m[2]) {
      if (m.index > at) out.push({ text: t.slice(at, m.index) })
      out.push({ text: m[1], url: m[2] })
      at = m.index + m[0].length
      continue
    }
    let u = m[0]
    const tail = /[.,;:!?。、，）)\]}»”’]+$/.exec(u)
    if (tail) {
      u = u.slice(0, -tail[0].length)
      // 주소 안에 여는 괄호가 남았으면 닫는 괄호 하나는 주소 몫(「…/wiki/A_(B)」, 검토 nit)
      if (tail[0][0] === ')' && (u.match(/\(/g)?.length ?? 0) > (u.match(/\)/g)?.length ?? 0)) u += ')'
    }
    if (u.length < 9) continue
    if (m.index > at) out.push({ text: t.slice(at, m.index) })
    out.push({ text: u, url: u })
    at = m.index + u.length
    re.lastIndex = at
  }
  if (at < t.length) out.push({ text: t.slice(at) })
  return out
}

export function boldParts(t: string): { text: string; strong: boolean }[] {
  const out: { text: string; strong: boolean }[] = []
  const re = /\*\*([^*\n]+)\*\*/g
  let at = 0
  for (let m = re.exec(t); m; m = re.exec(t)) {
    if (m.index > at) out.push({ text: t.slice(at, m.index), strong: false })
    out.push({ text: m[1], strong: true })
    at = m.index + m[0].length
  }
  if (at < t.length) out.push({ text: t.slice(at), strong: false })
  return out
}

/** 입력칸 ↵: 조합 중이면 넘김, ⇧↵ 줄바꿈, 빈 글은 아무것도 */
export function composeKey(e: { key: string; shift?: boolean; composing?: boolean; keyCode?: number }, text: string): 'send' | 'pass' | 'none' {
  if (e.key !== 'Enter' || e.shift || e.composing || e.keyCode === 229) return 'pass'
  return text.trim() ? 'send' : 'none'
}

/** 1040px 아래면 오른쪽 칸이 대화 위 접힌 띠(확인할 것만) */
export const EASY_SIDE_MIN = 1040
/** 이지 화면을 그릴지: rp.mode=easy면 넓은 화면(두 칸)·휴대폰 웹(탭 셋, 12/13 깎기 당겨 옴) 모두 */
export const showEasy = (mode: string) => mode === 'easy'

// ── 휴대폰 웹 이지(760px 이하, iPhone 이지 짜임: 오늘·대화·진행 세 탭 + 바닥 입력칸, 확인할 것은 시트) ──
export type EasyTab = 'today' | 'chat' | 'tasks' | 'results'
export type CabinPage = EasyTab | 'chats' | 'progress' | 'outputs'

export function cabinTab(page: CabinPage): EasyTab {
  if (page === 'chats') return 'chat'
  if (page === 'progress') return 'tasks'
  if (page === 'outputs') return 'results'
  return page
}
/** 「오늘」 머리 인사: 5–11시 아침 · 11–18시 오후 · 그 밖 저녁(iOS EasyView.greeting과 같음) */
export const greetingOf = (hour: number): 'morning' | 'afternoon' | 'evening' => (hour >= 5 && hour < 11 ? 'morning' : hour >= 11 && hour < 18 ? 'afternoon' : 'evening')
/** 「오늘」 묶음에 보이는 줄 수: 확인할 것 셋(넘으면 「모두 보기 N」 → 시트) · 일하는 중 셋(넘으면 「진행」 탭) · 끝난 일 다섯 */
export const PHONE_SHOWN = { review: 3, working: 3, done: 5 } as const
/** 휴대폰 확인할 것 줄 단추: 권한은 허용·거절(같은 폭 44), 질문·비서 결정은 「답하기」 → 시트(iPhone과 같음), 중대 결정은 「답하기」 → 세션(패스키·PIN 길 그대로) */
export function phoneAct(r: { kind: string; reqId?: string; askId?: string; manual?: boolean; decision?: unknown; options?: string[] }): 'allowDeny' | 'sheet' | 'session' {
  const a = reviewAct(r)
  if (a === 'allowDeny') return 'allowDeny'
  if (a === 'touchId') return 'session'
  return sheetAct(r) === 'details' ? 'session' : 'sheet'
}
/** 처음 묻는 화면(DESIGN 「처음 켜는 기준」): 이 브라우저에서 짝 맺기를 막 끝냈고 아직 묻지 않았을 때만. 이미 짝이 맺어져 있던 사람(업데이트)은 묻지 않고 일반 그대로 */
export const wantModeAsk = (s: { phone: boolean; justPaired: boolean; asked: boolean; mode: string | null }, on = EASY_ENABLED) => on && s.phone && s.justPaired && !s.asked && s.mode == null

// ── 이지 2차(DESIGN ui16b 「이지 2차 화면 규칙」) ──

/** 창 머리 사용량(E4 usage, seg 왼쪽): claude → codex, 5h 창 usedPct 반올림. 5h 창이 없고 7d 창만 있으면(Claude Ultra 등, 12/13 Q14)
 *  「{name} 이번 주 N%」(weekText, 웹 easy.usageWeek 틀 — 어순은 언어마다, 대시보드 usageLine과 같은 규칙). 창이 없고 limitedUntil만 있으면 「{name} 한도」, 값 없는 에이전트는 뺀다.
 *  90% 이상만 굵게(보이는 창 기준) */
export interface EasyUsageIn { agent: string; windows?: { kind: string; usedPct: number; resetsAt?: number }[]; limitedUntil?: number }
type UsageLabel = { text: string; strong: boolean; name: string; pct: number | null; weekly?: boolean }
export function easyUsage(list: EasyUsageIn[] | undefined, now: number, limitWord: (name: string) => string, weekText: (name: string, pct: number) => string = (name, pct) => `${name} week ${pct}%`): UsageLabel[] {
  const out: UsageLabel[] = []
  for (const ag of ['claude', 'codex']) {
    const a = list?.find((x) => x.agent === ag)
    if (!a) continue
    const name = AGENT_NAME(ag)
    const live = (kind: string) => (a.windows ?? []).find((x) => x.kind === kind && Number.isFinite(x.usedPct) && !(x.resetsAt && x.resetsAt <= now))
    const w = live('5h'), w7 = w ? undefined : live('7d')
    const pctOf = (u: number) => Math.max(0, Math.min(100, Math.round(u)))
    if (w) { const pct = pctOf(w.usedPct); out.push({ name, pct, text: `${name} ${pct}%`, strong: pct >= 90 }) }
    else if (w7) { const pct = pctOf(w7.usedPct); out.push({ name, pct, weekly: true, text: weekText(name, pct), strong: pct >= 90 }) }
    else if (a.limitedUntil && a.limitedUntil > now) out.push({ name, pct: null, text: limitWord(name), strong: true })
  }
  return out
}

/** 승인 시트가 다루는 줄: 중대 결정(gate)은 「Touch ID로 허용」 길이라 시트에 넣지 않는다 */
export const sheetable = (r: { kind: string; create?: unknown }) => r.kind !== 'gate' && !r.create // 프로젝트 고르기(create)는 시트가 아니라 대화의 카드로(DESIGN 「프로젝트 고르기 카드」)
/** 새 프로젝트 이름 고치기: 빈 이름이면 「만들기」 꺼짐. 앞뒤 빈칸은 뺀다(규칙·겹침은 서버가 봄) */
export const pickName = (s: string) => s.trim()

/** 시트 안 단추 꼴: 권한 허용·거절 · 비서 결정 동사 단추 모두 · 질문 번호 줄 · 그 밖(폴더 믿기·훅·화면 짐작·선택지 없는 질문)은 「자세히 보기」 */
export type SheetAct = 'allowDeny' | 'decide' | 'options' | 'details'
export function sheetAct(r: { kind: string; reqId?: string; askId?: string; manual?: boolean; decision?: unknown; options?: string[] }): SheetAct {
  if (r.kind === 'permission' && r.reqId && !r.manual) return 'allowDeny'
  if (r.kind === 'decide' && r.decision) return 'decide'
  // 서버 answer는 manual이거나 reqId가 없으면 409(화면에서 직접 답해야 함), ask는 askId로 답한다(iOS EasyAsk.options와 같은 조건)
  const n = r.options?.length ?? 0
  if (r.kind === 'question' && r.reqId && !r.manual && n > 0) return 'options'
  if (r.kind === 'ask' && r.askId && n > 0) return 'options'
  return 'details'
}
/** 시트의 비서 결정 단추: 모두(셋으로 줄이지 않음), primary가 첫째 */
export function decideAll(d: Pick<EasyDecision, 'actions' | 'primary'>): (EasyAction & { index: number; primary: boolean })[] {
  const all = d.actions.map((a, index) => ({ ...a, index, primary: a.id === d.primary }))
  return all.filter((a) => a.primary).concat(all.filter((a) => !a.primary))
}
/** 사실 「되돌리기」 값: yes 「됩니다」 · no 「안 됩니다」(600) · 그 밖 글 「됩니다(글)」 */
export function undoText(u: string, w: { yes: string; no: string; yesWith: (what: string) => string }): { text: string; strong: boolean } {
  return u === 'yes' ? { text: w.yes, strong: false } : u === 'no' ? { text: w.no, strong: true } : { text: w.yesWith(u), strong: false }
}
/** 답한 뒤 다음 차례: 남은 것이 있으면 같은 자리(줄이 빠져 다음 것이 당겨짐), 없으면 닫기 */
export function nextAfter(index: number, left: number): number | null {
  return left <= 0 ? null : Math.min(index, left - 1)
}

/** 「대화로 돌아가기」 키: Mac ⌘[ (esc는 터미널 몫) */
export const isBackKey = (e: { key: string; metaKey?: boolean; ctrlKey?: boolean; altKey?: boolean; shiftKey?: boolean }) => e.key === '[' && !!e.metaKey && !e.ctrlKey && !e.altKey && !e.shiftKey

/** 동사 단추 같은 폭 칸 수(검토 12/12): 가장 긴 단추가 한 칸에 들어가면 n칸 한 줄, 아니면 절반 칸(넷 → 2×2, 셋 → 2+1, 마지막 줄 남은 칸은 비움), 그것도 안 되면 한 칸 */
export function fitCols(n: number, widest: number, box: number, gap: number): number {
  const fits = (c: number) => c * widest + (c - 1) * gap <= box
  if (n <= 1 || fits(n)) return Math.max(1, n)
  const half = Math.ceil(n / 2) // 넷이면 3+1이 아니라 2×2
  return half > 1 && fits(half) ? half : 1
}

// ── 아침 브리핑(E5, DESIGN ui16b·ui18c) ──
export interface EasyBriefSwitch { at: string; from: string; to: string; why: string }
export interface EasyBrief { date: string; at: string; from: string; to: string; text?: string; done: EasyCardView[]; switches: EasyBriefSwitch[]; blocked: { kind: string; sessionId: string; reqId?: string; askId?: string }[] }
export interface BriefSeen { date: string; seen: number }

const pad2 = (n: number) => String(n).padStart(2, '0')
export const localDay = (t: number) => { const d = new Date(t); return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}` }

/** today?seen= 값: 「오늘 브리핑 시각 전에 마지막으로 본 시각」을 그날 내내 같게(서버 easy_brief.go).
 *  브리핑 시각 전이면 보내지 않고(서버도 없음) 저장도 그대로, 시각 뒤 처음이면 그때까지 마지막으로 본 시각을 그날 값으로 붙든다 */
export function briefSeen(now: number, at: string | null | undefined, stored: BriefSeen | null, lastSeen: number | null): { seen?: number; store: BriefSeen | null } {
  const m = at ? /^(\d\d):(\d\d)$/.exec(at) : null
  if (!m) return { store: stored }
  const d = new Date(now)
  const briefAt = new Date(d.getFullYear(), d.getMonth(), d.getDate(), Number(m[1]), Number(m[2])).getTime()
  if (now < briefAt) return { store: stored }
  const day = localDay(now)
  if (stored?.date === day) return { seen: stored.seen > 0 ? stored.seen : undefined, store: stored }
  const seen = lastSeen && lastSeen > 0 ? lastSeen : 0
  return { seen: seen || undefined, store: { date: day, seen } }
}

/** 결과 한 문장: 서버 text, 없으면(1단계) 「확인할 것 N · 끝난 일 N · 에이전트 바꿈 N」 — 급한 것 먼저, 0인 마디 뺌(DESIGN ui18d, 12/12 개발총괄 닫음).
 *  확인할 것은 blocked 전체 수(목록에서만 오늘 review와 겹치는 것을 뺌), 바꿈은 limit·missing 모두. 셋 다 0이면 서버가 브리핑을 만들지 않는다 */
export function briefLine(b: Pick<EasyBrief, 'text' | 'done' | 'switches' | 'blocked'>, w: { review: (n: number) => string; done: (n: number) => string; switched: (n: number) => string; sep: string }): string {
  if (b.text?.trim()) return b.text.trim()
  return [b.blocked.length ? w.review(b.blocked.length) : '', b.done.length ? w.done(b.done.length) : '', b.switches.length ? w.switched(b.switches.length) : ''].filter(Boolean).join(w.sep)
}

/** 브리핑 목록의 확인할 것: 오늘 「확인할 것」 묶음과 같은 것은 빼고(두 번 두지 않음) — 셈(줄)은 전체 수 */
export const briefBlockedList = <T extends { kind: string; sessionId: string; reqId?: string; askId?: string }>(blocked: T[], review: { kind: string; sessionId: string; reqId?: string; askId?: string }[]) => {
  const k = (r: { kind: string; sessionId: string; reqId?: string; askId?: string }) => `${r.kind}:${r.sessionId}:${r.reqId ?? r.askId ?? ''}`
  const open = new Set(review.map(k))
  return blocked.filter((r) => !open.has(k(r)))
}

/** 끝난 줄 다섯까지, 넘으면 「그 밖에 N」 */
export const BRIEF_DONE_SHOWN = 5

// ── 묶음 결정(DESIGN ui21 「묶음 결정」, 서버 7c767ac) ──
/** 묶음인지: items가 2개 이상일 때만. 옛 서버(items 없음)나 1개는 지금 결정 그대로 */
export const batchItems = (d?: Pick<EasyDecision, 'items'> | null): EasyBatchItem[] | null => (d?.items && d.items.length >= 2 ? d.items : null)
/** 확인할 것 줄 메타 맨 앞: 「일 {n}개」, 항목 프로젝트가 모두 같고 알면 「일 {n}개 · {프로젝트}」 */
export function batchMeta(items: EasyBatchItem[], projectOf: (ticket: string) => string | undefined, word: (n: number) => string): string {
  const ps = new Set(items.map((x) => projectOf(x.ticket) ?? ''))
  const one = ps.size === 1 ? [...ps][0] : ''
  return one ? `${word(items.length)} · ${one}` : word(items.length)
}
/** 프로젝트를 항목 메타에 적을지: 묶음 안 프로젝트가 둘 이상일 때만 */
export const batchManyProjects = (items: EasyBatchItem[], projectOf: (ticket: string) => string | undefined) => new Set(items.map((x) => projectOf(x.ticket) ?? '')).size > 1
/** 답 몸통의 items: 다 골랐으면 빼고(서버: 빼면 전부), 하나라도 뺐으면 고른 티켓만(차례는 항목 차례). 하나도 없으면 null(보내지 않음) */
export function batchBody(items: EasyBatchItem[], picked: ReadonlySet<string>): { items?: string[] } | null {
  const sel = items.filter((x) => picked.has(x.ticket)).map((x) => x.ticket)
  if (!sel.length) return null
  return sel.length === items.length ? {} : { items: sel }
}
/** 단추 줄 위 한 줄: 하나도 없음 · 모두 · 고른 m개 */
export const applyLine = (n: number, m: number): { key: 'easy.batch.pickOne' | 'easy.batch.applyAll' | 'easy.batch.applyN'; vars: { n?: number; m?: number } } =>
  m === 0 ? { key: 'easy.batch.pickOne', vars: {} } : m === n ? { key: 'easy.batch.applyAll', vars: { n } } : { key: 'easy.batch.applyN', vars: { m } }
/** 답한 뒤: blocked가 있으면 시트를 넘기지 않고 결과를 보인다. chosen 수는 「「단추」 · m개에 답했습니다」의 m */
export function batchOutcome(res: BatchResult[] | undefined): { stay: boolean; chosen: number } {
  const list = res ?? []
  return { stay: list.some((x) => x.result === 'blocked'), chosen: list.filter((x) => x.result === 'chosen').length }
}

/** 비서 세션 자신의 확인 줄(비서 폴더 신뢰 화면 등): 서버 세션 이름 「Porter」·기본 프로젝트 id 대신 화면 언어의 비서 이름 하나(12/13 첫 이지 실기) */
export const nameAssistant = <R extends { assistant?: boolean; title: string; project?: string }>(r: R, name: string): R => (r.assistant ? { ...r, title: name, project: undefined } : r)

// ── 저장소(1.4.1, DESIGN 「저장소」, 서버 검토 easy_store.go) ──
/** 결과물(서버 Output): artifact · pr · deploy · file */
export interface EasyOut { kind: string; url?: string; path?: string; title?: string; at?: string; /** 말 속 파일 결과물이 있는 세션(서버 검토 preview): 열기·미리 보기는 이 세션으로 */ session?: string }
/** 저장소 결과물 한 줄(서버 easyOutput): ticket이 빈 값이면 비서 말에서 나옴 */
export interface EasyOutRow extends EasyOut { project?: string; ticket?: string; chat: string; /** kind done: 그 일의 작업 세션 수(2 이상이면 목록) */ workers?: number; /** kind done: 그 세션이 보관됨(보관함 항목 id=ticket) */ shelved?: boolean }
/** 이전 대화 한 줄(서버 easyChatView). id는 c<경계 seq>(처음 대화는 c0) */
export interface EasyChatRow { id: string; title: string; summary?: string; byAssistant?: boolean; startedAt: string; endedAt?: string; current?: boolean; tasks: number; outputs: number }
/** 대화 하나(GET /api/easy/chats/{id}). trimmed = 앞부분 원문이 한도로 지워짐 */
export interface EasyChatPage { chat: EasyChatRow; items: EasyItem[]; cards: Record<string, EasyCardView>; decisions?: Record<string, EasyDecision>; outputs: EasyOutRow[]; trimmed: boolean }
export type StorePeriod = 'all' | 'today' | 'week' | 'month'
/** 기간 칩 → since(그 기간의 시작, 기기 시각). 이번 주는 월요일 0시 */
export function periodSince(p: StorePeriod, now: Date): Date | null {
  if (p === 'all') return null
  const d = new Date(now.getFullYear(), now.getMonth(), now.getDate())
  if (p === 'week') d.setDate(d.getDate() - ((d.getDay() + 6) % 7))
  if (p === 'month') d.setDate(1)
  return d
}
/** 줄 날짜: 오늘이면 시각, 어제, 그 전은 날짜 */
export function dayLabel(at: string, now: Date, w: { today: (time: string) => string; yesterday: string; date: (d: Date) => string; time: (d: Date) => string }): string {
  const t = new Date(at)
  if (Number.isNaN(t.getTime())) return ''
  const day = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime()
  const diff = Math.round((day(now) - day(t)) / 86400000)
  return diff <= 0 ? w.today(w.time(t)) : diff === 1 ? w.yesterday : w.date(t)
}
/** 결과물 이름: 제목 → 파일 이름 → 주소 끝 */
export function outName(o: EasyOut): string {
  if (o.title) return o.title
  if (o.path) return o.path.split('/').filter(Boolean).pop() ?? o.path
  if (o.url) { try { const u = new URL(o.url); return u.hostname + u.pathname.replace(/\/$/, '') } catch { return o.url } }
  return ''
}
/** 결과물 목록 찾기(서버 outputs에는 q가 없어 화면에서): 이름·경로·주소·프로젝트 */
export function outMatch(o: EasyOutRow, q: string): boolean {
  const w = q.trim().toLowerCase()
  return !w || [outName(o), o.path, o.url, o.project].some((x) => x?.toLowerCase().includes(w))
}
/** 결과물 「열기」 단추는 만든 파일에만(DESIGN 「열기」), 바깥 링크는 줄을 누르면 엶 */
export const outOpenable = (o: Pick<EasyOutRow, 'kind' | 'path' | 'session' | 'ticket'>) => o.kind === 'file' && !!o.path && !(o.session || o.ticket)?.includes('~')

// Mac에서는 문서를 기본 앱으로 열고 코드나 실행 파일은 앱 안에서 미리 본다.
export function outputAction(path: string, how: 'open' | 'reveal', phone: boolean) {
  if (how === 'reveal') return 'reveal'
  return !phone && /\.(?:md|markdown|html?|txt|pdf|png|jpe?g|gif|webp|rtf|docx|xlsx|pptx|csv)$/i.test(path) ? 'open' : 'preview'
}


/** 작업 세션 한 줄(GET /api/easy/cards/{ticket}/workers → {card, workers}, 서버 검토 easyWorkerView). 보관된(shelved) 세션도 빠지지 않는다 */
export interface EasyWorker {
  /** 들여다볼 세션 id(= ticket, 보관되면 보관함 항목 id와 같음, 직접 하는 일은 비서 id) */
  id: string; ticket?: string; role?: string; agent: string; project?: string
  state: 'working' | 'waiting' | 'queued' | 'done' | 'stopped' | 'failed' | string
  /** 하는 일 한 줄(첫 일꾼만, 비서 status lines 첫 줄). 없으면 「일하는 중」 */
  doing?: string
  /** 일꾼마다 끝난 일 한 문장. 없으면 카드 summary */
  summary?: string; createdAt?: string; doneAt?: string; waiting?: string
  shelved?: boolean; direct?: boolean
}
export interface EasyWorkers { card: EasyCardView; workers: EasyWorker[] }
const WORKER_RANK: Record<string, number> = { waiting: 0, working: 1, queued: 2 }
/** 차례(DESIGN): waiting → working → queued → done·stopped·failed, 같은 무리 안은 만든 때 순 */
export function workerOrder<T extends Pick<EasyWorker, 'state' | 'createdAt'>>(rows: T[]): T[] {
  const r = (s: string) => WORKER_RANK[s] ?? 3
  const t = (x: T) => Date.parse(x.createdAt ?? '') || 0
  return [...rows].sort((a, b) => r(a.state) - r(b.state) || t(a) - t(b))
}
/** 역할 이름: 서버 role, 없으면 「담당」. 같은 이름이 둘 이상이면 둘째부터 번호(「담당 2」·「검토 2」) */
export function roleLabels(rows: Pick<EasyWorker, 'role'>[], w: { base: string; numbered: (n: number) => string }): string[] {
  const seen = new Map<string, number>()
  return rows.map((x) => {
    const name = x.role?.trim() || ''
    const k = name || w.base // 빈 역할은 「담당」으로 바꾼 뒤 센다(서버 role 「담당」과 같은 이름으로, 검토)
    const n = (seen.get(k) ?? 0) + 1
    seen.set(k, n)
    if (n === 1) return k
    return name ? `${name} ${n}` : w.numbered(n)
  })
}
export type WorkerWords = { working: string; waiting: string; queued: string; done: string; stopped: string; failed: string; archived: (s: string) => string; finished: (s: string) => string }
/** 줄 둘째 글: 하는 중이면 「{agent} · {하는 일 또는 상태} · {걸린 시간}」, 마친 세션은 「보관됨 · {summary}」(보관 전 「마침 · {summary}」, summary 없으면 끝난 일 문장) */
export function workerSub(x: EasyWorker, w: WorkerWords, o: { agent: string; took: string; doneSay?: string }): string {
  if (x.state === 'done') { const s = x.summary || o.doneSay || ''; return s ? (x.shelved ? w.archived(s) : w.finished(s)) : w.done }
  const say = x.state === 'working' ? x.doing || w.working : x.state === 'waiting' ? w.waiting : x.state === 'queued' ? w.queued : x.state === 'failed' ? w.failed : w.stopped
  return [o.agent, say, o.took].filter(Boolean).join(' · ')
}
/** 상태 아이콘: failed는 빨간(needs), stopped는 쉼 */
export const workerStatus = (s: string): 'running' | 'needs' | 'queued' | 'done' | 'idle' => (s === 'working' ? 'running' : s === 'waiting' || s === 'failed' ? 'needs' : s === 'queued' ? 'queued' : s === 'done' ? 'done' : 'idle')

/** Keep the assistant's wording first. Fill missing choices without issuing an extra model request. */
export function nextChoices(s: string[] | undefined, defaults: string[]) {
  const chips = suggestChips(s)
  return chips.length >= 2 ? chips : suggestChips([...chips.map(c => c.text), ...defaults]).slice(0, 2)
}

export function latestOutput(items: EasyItem[], saved: EasyOutRow[]) {
  const first = items[0]
  const id = 'c' + (first && isNewChat(first) ? first.seq : 0)
  let latest: EasyOutRow | undefined
  const consider = (o: EasyOutRow) => {
    if (o.chat !== id || (o.kind === 'file' ? !o.path : !/^https?:\/\//i.test(o.url ?? ''))) return
    if (!latest || (Date.parse(o.at ?? '') || 0) >= (Date.parse(latest.at ?? '') || 0)) latest = o
  }
  for (const o of saved) consider(o)
  for (const i of items) if (i.role === 'assistant') {
    for (const o of i.outputs ?? []) consider({ ...o, chat: id, at: o.at || i.at })
  }
  return latest
}
