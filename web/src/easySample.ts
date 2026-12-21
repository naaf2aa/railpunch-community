// Mac 이지 화면 예시 데이터(서버 없음: 캡처·처음 보는 사람용). 글은 iOS 예시 모드(검토 demo.easy.*)와 같은 문장.
import { t as tr } from './i18n/core'
import type { BatchResult, EasyChat, EasyChatPage, EasyChatRow, EasyOutRow, EasyWorker } from './easyRules'
import type { StoreSample } from './EasyStore'
import type { EasyReviewRow, EasyTodayFull } from './Easy'

export function sampleEasy(empty = false, brief = false, batch = false, settled = false, direct = false, wrap = false, pick = false): { chat: EasyChat; today: EasyTodayFull } {
  if (empty) return { chat: { items: [], cards: {}, seq: 0, assistant: null, macs: { others: 0 } }, today: { review: [], working: [], queued: [], done: [] } }
  const card1 = { ticket: 'R-12', project: 'app', agent: 'claude', title: tr('easy.demo.card1'), state: 'waiting', code: 'waiting',
    status: { steps: [tr('easy.step.write'), tr('easy.step.review'), tr('easy.step.approve')], step: 1, lines: [{ agent: 'claude', text: tr('easy.demo.line1'), done: true }, { agent: 'codex', text: tr('easy.demo.line3') }] }, workers: 4 }
  const card2 = { ticket: 'R-13', project: 'blog', agent: 'claude', title: tr('easy.demo.card2'), state: 'working', code: 'working', status: { lines: [{ agent: 'claude', text: tr('easy.demo.line2') }] } }
  // #wrap=1: 맡긴 일이 모두 끝나 차장이 「결과를 정리하는 중」(1.4.1 ③) · #settled=1: 끝난 일이라 추천 칩 + 검토 칩(1.4.1 ④-2)
  if (wrap || settled) {
    Object.assign(card1, { state: 'done', code: 'done', status: { ...card1.status, step: 2, lines: [{ agent: 'claude', text: tr('easy.demo.line1'), done: true }, { agent: 'codex', text: tr('easy.demo.line3'), done: true }] } })
    Object.assign(card2, { state: 'done', code: 'done', doneAt: '2026-12-13T09:00:00Z' })
    Object.assign(card1, { doneAt: '2026-12-13T10:05:00Z' }) // 차장 마지막 말(10:00) 뒤에 끝난 일만 정리하는 중
  }
  const cardDirect = { ticket: 'R-9~a1', agent: 'claude', title: tr('easy.demo.brief1'), state: 'working', code: 'working', direct: true, session: 'R-9', createdAt: new Date(Date.now() - 60000).toISOString() }
  const card3 = { ticket: 'R-11', project: 'app', agent: 'codex', title: tr('easy.demo.done1'), state: 'done', code: 'done', summary: tr('easy.demo.done1') }
  return {
    chat: {
      seq: 6, agent: 'claude', macs: { others: 1 }, settled: settled ? 5 : 0, // #settled=1: 끝남 두 단추 예시
      ...(settled ? { suggest: [tr('easy.demo.sug1'), tr('easy.demo.sug2'), tr('easy.demo.sug3')], review: { agent: 'codex', card: 'R-12' } } : {}),
      assistant: wrap ? { id: 'R-9', agent: 'claude', state: 'working', phase: 'wrapping' } : { id: 'R-9', agent: 'claude', state: 'idle' },
      items: [
        { seq: 1, role: 'user', text: tr('easy.demo.ask') },
        { seq: 2, role: 'assistant', text: tr('easy.demo.split') },
        { seq: 3, role: 'card', ticket: 'R-12' },
        { seq: 4, role: 'card', ticket: 'R-13' },
        { seq: 5, role: 'assistant', text: tr('easy.demo.report'), at: '2026-12-13T10:00:00Z' },
        { seq: 6, role: 'system', code: 'agent-switch', from: 'claude', to: 'codex', why: 'limit' },
        // #direct=1: 차장이 직접 하는 일 카드 + 말 속 파일 결과물 줄(DESIGN 「직접 하는 일」·「열기」)
        // #pick=1: 프로젝트 고르기 카드(DESIGN 「프로젝트 고르기 카드」, 서버 create)
        ...(pick ? [{ seq: 9, role: 'assistant', text: tr('easy.demo.pickQ') }] : []),
        ...(direct ? [{ seq: 7, role: 'card', ticket: 'R-9~a1' }, { seq: 8, role: 'assistant', text: tr('easy.demo.brief1') + ' [1.4.1](https://claude.ai/artifact/example)', outputs: [{ kind: 'file', path: 'notes/1.4.1.ko.md' }, { kind: 'artifact', url: 'https://claude.ai/artifact/example2', title: tr('easy.demo.card1') }] }] : []),
      ],
      usage: [{ agent: 'claude', windows: [{ kind: '5h', usedPct: 91.6 }] }, { agent: 'codex', windows: [{ kind: '5h', usedPct: 35.2 }] }],
      cards: { 'R-12': card1, 'R-13': card2, ...(direct ? { 'R-9~a1': cardDirect } : {}) },
    },
    today: {
      review: settled || wrap ? [] : pick ? [{ kind: 'ask', ticket: 'R-9', sessionId: 'R-9', assistant: true, title: tr('easy.demo.pickQ'), text: tr('easy.demo.pickQ'), askId: 'p1', options: ['app', 'blog', tr('easy.demo.pickNew')], create: { name: tr('easy.demo.pickName'), choice: 2, dir: `~/dev/${tr('easy.demo.pickName')}` } }] : [{ kind: 'permission', ticket: 'R-12', sessionId: 'R-12', project: 'app', title: tr('easy.demo.card1'), text: tr('easy.demo.perm'), reqId: 'q1' },
        { kind: 'decide', ticket: 'R-12', sessionId: 'R-12', project: 'app', title: tr('easy.demo.card1'), askId: 'd1',
          decision: batch ? batchDecision() : { id: 'd1', question: tr('easy.demo.decideQ'), detail: tr('easy.demo.decideDetail'), state: 'open', primary: 'up', files: ['notes/1.3.0.ko.md', 'notes/1.3.0.en.md'],
            facts: { where: 'app · TestFlight', who: tr('easy.demo.factWho'), undo: tr('easy.demo.factUndo') },
            actions: [{ id: 'up', label: tr('easy.demo.actUpload') }, { id: 'am', label: tr('easy.demo.actMorning') }, { id: 'fix', label: tr('easy.demo.actFix') }, { id: 'stop', label: tr('easy.demo.actStop') }] } }],
      working: wrap || settled ? [] : [card1, card2],
      queued: [{ ticket: 'R-14', agent: 'claude', title: tr('easy.demo.queued'), state: 'queued', code: 'queued', ahead: 2 }],
      done: [card3],
      // 아침 브리핑 예시(#brief=1): 확인할 것 1(오늘 묶음과 같아 목록에서는 빠짐) · 끝난 일 6(다섯 + 그 밖에 1) · 바꿈 1
      ...(brief ? { brief: { date: '2026-12-13', at: '07:30', from: '2026-12-12T22:40:00+09:00', to: '2026-12-13T07:30:00+09:00',
        done: [card3, { ...card3, ticket: 'R-10', summary: tr('easy.demo.line2') }, ...(['brief1', 'brief2', 'brief3', 'brief4'] as const).map((k, i) => ({ ...card3, ticket: `R-${8 - i}`, summary: tr(`easy.demo.${k}`) }))],
        switches: [{ at: '2026-12-13T02:14:00+09:00', from: 'claude', to: 'codex', why: 'limit' }],
        blocked: [{ kind: 'permission', sessionId: 'R-12', reqId: 'q1' }] } } : {}),
    },
  }
}

/** 묶음 결정 예시(#batch=1): 일 넷(app 둘 · blog 하나 · 카드 없는 하나), 끝난 일 하나는 「닫힘」 */
function batchDecision() {
  return { id: 'd1', question: tr('easy.demo.decideQ'), detail: tr('easy.demo.decideDetail'), state: 'open', primary: 'up',
    facts: { where: 'app · TestFlight', who: tr('easy.demo.factWho') },
    actions: [{ id: 'up', label: tr('easy.demo.actUpload') }, { id: 'am', label: tr('easy.demo.actMorning') }],
    items: [
      { ticket: 'R-12', files: ['notes/1.3.0.ko.md', 'notes/1.3.0.en.md'], undo: tr('easy.demo.factUndo') },
      { ticket: 'R-11', closed: true, files: ['mac/Settings.swift'], undo: 'no' },
      { ticket: 'R-13', undo: 'yes' },
      { ticket: 'R-10', title: tr('easy.demo.brief1') },
    ] }
}
/** 예시 답: 고른 것 중 R-12는 막힘(중대 결정 대기), R-10은 막힘(사라짐), 나머지 고른 것은 적용, 뺀 것은 skipped. 결과 화면을 서버 없이 보려고 */
export function sampleBatch(r: EasyReviewRow, body?: { items?: string[] }): BatchResult[] | undefined {
  const items = r.decision?.items
  if (!items || items.length < 2) return undefined
  const sel = new Set(body?.items ?? items.map((x) => x.ticket))
  return items.map((x) => !sel.has(x.ticket) ? { ticket: x.ticket, result: 'skipped' } : x.ticket === 'R-12' ? { ticket: x.ticket, result: 'blocked', why: 'gate' } : x.ticket === 'R-10' ? { ticket: x.ticket, result: 'blocked', why: 'gone' } : { ticket: x.ticket, result: 'chosen' })
}

/** 저장소 예시(#view=store, 휴대폰 #tab=store): 지난 대화 셋(지금 대화 포함) · 결과물 넷(PR·파일·Artifact·배포) */
export function sampleStore(): StoreSample {
  const day = (d: number, h: number, m = 0) => { const t = new Date(); t.setDate(t.getDate() - d); t.setHours(h, m, 0, 0); return t.toISOString() }
  const chats: EasyChatRow[] = [
    { id: 'c14', title: tr('easy.demo.ask'), summary: tr('easy.demo.report'), startedAt: day(0, 19, 2), current: true, tasks: 2, outputs: 2 },
    { id: 'c7', title: tr('easy.demo.queued'), summary: tr('easy.demo.brief1'), byAssistant: true, startedAt: day(1, 21, 10), endedAt: day(1, 21, 40), tasks: 1, outputs: 1 },
    { id: 'c0', title: tr('easy.demo.card2'), summary: tr('easy.demo.brief4'), startedAt: day(3, 9, 5), endedAt: day(3, 9, 50), tasks: 1, outputs: 1 },
  ]
  const outputs: EasyOutRow[] = [
    { kind: 'pr', url: 'https://github.com/example/app/pull/42', title: '#42 ' + tr('easy.demo.card1'), project: 'app', ticket: 'R-12', chat: 'c14', at: day(0, 19, 20) },
    { kind: 'file', path: 'notes/1.4.1.ko.md', project: 'app', ticket: 'R-12', chat: 'c14', at: day(0, 19, 18) },
    { kind: 'done', title: tr('easy.demo.line1'), project: 'app', ticket: 'R-12', chat: 'c14', at: day(0, 19, 16), workers: 4 },
    { kind: 'artifact', url: 'https://claude.ai/artifact/example', title: tr('easy.demo.queued'), chat: 'c7', at: day(1, 21, 38) },
    { kind: 'deploy', url: 'https://blog.example.com', project: 'blog', ticket: 'R-8', chat: 'c0', at: day(3, 9, 48) },
  ]
  const base = sampleEasy()
  const pages: Record<string, EasyChatPage> = {}
  for (const c of chats) pages[c.id] = { chat: c, items: base.chat.items, cards: base.chat.cards, outputs: outputs.filter((o) => o.chat === c.id), trimmed: c.id === 'c0' }
  return { chats, outputs, pages }
}

/** 작업 세션 목록 예시(R-12: 쓰기 마침·보관됨, 검토 하는 중, 검토 2 차례, 역할 없는 세션 답 기다림) */
export function sampleWorkers(ticket: string): EasyWorker[] {
  if (ticket !== 'R-12') return []
  const ago = (m: number) => new Date(Date.now() - m * 60000).toISOString()
  return [
    { id: 'R-12', role: tr('easy.step.write'), agent: 'claude', state: 'done', summary: tr('easy.demo.line1'), createdAt: ago(40), doneAt: ago(12), shelved: true },
    { id: 'R-14', role: tr('easy.step.review'), agent: 'codex', state: 'working', doing: tr('easy.demo.line3'), createdAt: ago(11) },
    { id: 'R-15', role: tr('easy.step.review'), agent: 'claude', state: 'queued', createdAt: ago(10) },
    { id: 'R-16', agent: 'claude', state: 'waiting', createdAt: ago(9) },
  ]
}
