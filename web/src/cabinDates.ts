import type { EasyCardView, EasyOutRow } from './easyRules'

export type CabinKind = 'results' | 'tasks'

// 자정이나 일광 절약 시간 경계를 넘을 때도 기기의 달력 날짜로 이동한다.
export function moveDay(date: Date, delta: number) {
  return new Date(date.getFullYear(), date.getMonth(), date.getDate() + delta, 12)
}

export function weekDays(date: Date) {
  return Array.from({ length: 7 }, (_, i) => moveDay(date, i - date.getDay()))
}

export function cabinRows(kind: CabinKind, day: Date | null, query: string, cards: EasyCardView[], outputs: EasyOutRow[]) {
  const byTicket = new Map<string, EasyCardView>()
  for (const o of outputs) {
    if (o.kind === 'done' && o.ticket && !byTicket.has(o.ticket)) {
      byTicket.set(o.ticket, { ticket: o.ticket, project: o.project, agent: '', title: o.title || o.ticket,
        state: 'done', doneAt: o.at, workers: o.workers, shelved: o.shelved })
    }
  }
  for (const c of cards) byTicket.set(c.ticket, c)
  const q = query.trim().toLowerCase()
  const rows: { card: EasyCardView; date: Date }[] = []
  for (const card of byTicket.values()) {
    if (kind === 'results' && card.state !== 'done') continue
    const date = new Date((kind === 'results' ? card.doneAt : card.createdAt || card.doneAt) || '')
    if (!Number.isFinite(date.getTime()) || (day && date.toDateString() !== day.toDateString())) continue
    if (q && ![card.title, card.project, card.summary, card.status?.summary].some(s => s?.toLowerCase().includes(q))) continue
    rows.push({ card, date })
  }
  return rows.sort((a, b) => b.date.getTime() - a.date.getTime())
}
