import { Fragment, type ReactNode } from 'react'
import { t as tr } from './i18n/core'
import { noWrapColumn } from './wikiBody'
import { titleLabel } from './wikiTitle'

// 작은 마크다운 보기: 제목·목록·인용·코드·표·굵게·코드·링크만. HTML은 그대로 글자로 보인다(innerHTML을 쓰지 않는다).
// 보관 문서와 위키 노트는 에이전트가 쓴 글이 섞이므로 스크립트가 끼어들 틈을 두지 않는다.

/** 위키 링크: [[제목]]과, 본문에 나온 다른 노트·오브젝트 이름을 저절로 링크로 바꾼다. */
export type WikiLinks = {
  /** 이 프로젝트 위키의 모든 노트 제목("폴더/이름") */
  titles: string[]
  /** 지금 보는 노트(자기 자신은 링크하지 않는다) */
  self?: string
  open: (title: string) => void
  /** 없는 [[제목]]을 눌렀을 때(만들기). 없으면 눌러도 아무 일 없음 */
  create?: (title: string) => void
}

type Ctx = { links?: WikiLinks; resolve?: (t: string) => string | null; auto?: RegExp | null; termOf?: Map<string, string>; used: Set<string> }

const esc = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const wordy = (c: string | undefined) => !!c && /[A-Za-z0-9_]/.test(c)

function makeCtx(links?: WikiLinks): Ctx {
  if (!links) return { used: new Set() }
  const full = new Map(links.titles.map((t) => [t.toLowerCase(), t]))
  const termOf = new Map<string, string>() // 이름(소문자) → 제목. 오브젝트가 앞선다
  const leaf = (t: string) => t.slice(t.lastIndexOf('/') + 1)
  for (const t of [...links.titles].sort((a, b) => Number(b.startsWith('오브젝트/')) - Number(a.startsWith('오브젝트/')))) { // i18n-ok
    const n = leaf(t)
    if (t === links.self || [...n].length < 2 || [...n].length > 30 || termOf.has(n.toLowerCase())) continue
    termOf.set(n.toLowerCase(), t)
  }
  const terms = [...termOf.keys()].sort((a, b) => b.length - a.length)
  return {
    links,
    termOf,
    used: new Set(),
    auto: terms.length ? new RegExp(terms.map(esc).join('|'), 'gi') : null,
    resolve: (t) => full.get(t.toLowerCase()) ?? termOf.get(leaf(t).toLowerCase()) ?? null,
  }
}

// 글 조각에서 이름을 찾아 링크로(노트마다 처음 나온 한 번만, 영어 낱말은 낱말 경계에서만)
function autolink(text: string, key: string, ctx: Ctx): ReactNode[] {
  if (!ctx.auto || !ctx.links || !ctx.termOf) return [text]
  const out: ReactNode[] = []
  let last = 0
  let i = 0
  ctx.auto.lastIndex = 0
  let m: RegExpExecArray | null
  while ((m = ctx.auto.exec(text))) {
    const title = ctx.termOf.get(m[0].toLowerCase())
    const ascii = /^[\x00-\x7f]+$/.test(m[0])
    if (!title || ctx.used.has(title) || (ascii && (wordy(text[m.index - 1]) || wordy(text[m.index + m[0].length])))) continue
    ctx.used.add(title)
    if (m.index > last) out.push(text.slice(last, m.index))
    const open = ctx.links.open
    out.push(<button key={`${key}-a${i++}`} type="button" className={`wl${title.startsWith('오브젝트/') ? ' wl--obj' : ''}`} title={titleLabel(title)} onClick={() => open(title)}>{m[0]}</button>) // i18n-ok
    last = m.index + m[0].length
  }
  if (last < text.length) out.push(text.slice(last))
  return out
}

function inline(text: string, key: string, ctx: Ctx = { used: new Set() }): ReactNode[] {
  const out: ReactNode[] = []
  const re = /(`[^`]+`)|(\*\*[^*]+\*\*)|(\[([^\]]+)\]\((https?:\/\/[^\s)]+)\))|(_[^_\s][^_]*_)|(\[\[([^\]\n]{1,120})\]\])/g
  let last = 0
  let m: RegExpExecArray | null
  let i = 0
  const plain = (t: string, k: string) => autolink(t, k, ctx)
  while ((m = re.exec(text))) {
    if (m.index > last) out.push(...plain(text.slice(last, m.index), `${key}-p${i}`))
    const k = `${key}-${i++}`
    if (m[1]) out.push(<code key={k}>{m[1].slice(1, -1)}</code>)
    else if (m[2]) out.push(<b key={k}>{plain(m[2].slice(2, -2), k)}</b>)
    else if (m[3]) out.push(<a key={k} href={m[5]} target="_blank" rel="noopener noreferrer">{m[4]}</a>)
    else if (m[6]) out.push(<i key={k}>{plain(m[6].slice(1, -1), k)}</i>)
    else if (m[7]) {
      const raw = m[8].trim()
      const label = raw.slice(raw.lastIndexOf('/') + 1)
      const hit = ctx.resolve?.(raw) ?? null
      if (!ctx.links) out.push(label)
      else if (hit) { ctx.used.add(hit); const open = ctx.links.open; out.push(<button key={k} type="button" className={`wl${hit.startsWith('오브젝트/') ? ' wl--obj' : ''}`} title={titleLabel(hit)} onClick={() => open(hit)}>{label}</button>) } // i18n-ok
      else if (ctx.links.create) { const create = ctx.links.create; out.push(<button key={k} type="button" className="wl wl--new" title={tr('markdown.noNoteYetClick', { raw })} onClick={() => create(raw)}>{label}</button>) }
      else out.push(<span key={k} className="wl wl--new">{label}</span>)
    }
    last = m.index + m[0].length
  }
  if (last < text.length) out.push(...plain(text.slice(last), `${key}-pe`))
  return out
}

export function Markdown({ text, links }: { text: string; links?: WikiLinks }) {
  const ctx = makeCtx(links)
  // 머리말(---로 둘러싼 맨 위)은 숨긴다
  let src = text.replace(/\r/g, '')
  if (src.startsWith('---\n')) {
    const end = src.indexOf('\n---', 4)
    if (end > 0) src = src.slice(end + 4)
  }
  const lines = src.split('\n')
  const blocks: ReactNode[] = []
  let i = 0
  let n = 0
  while (i < lines.length) {
    const l = lines[i]
    const k = `b${n++}`
    if (l.startsWith('```')) {
      const body: string[] = []
      i++
      while (i < lines.length && !lines[i].startsWith('```')) body.push(lines[i++])
      i++
      blocks.push(<pre key={k} className="md__code">{body.join('\n')}</pre>)
      continue
    }
    const h = /^(#{1,4})\s+(.*)/.exec(l)
    if (h) {
      const lvl = h[1].length
      const C = (['h2', 'h3', 'h4', 'h5'] as const)[lvl - 1]
      blocks.push(<C key={k} className="md__h">{inline(h[2], k, { ...ctx, auto: null })}</C>)
      i++
      continue
    }
    if (l.startsWith('|')) {
      const rows: string[][] = []
      while (i < lines.length && lines[i].startsWith('|')) {
        if (!/^\|[\s:|-]+\|$/.test(lines[i])) rows.push(lines[i].slice(1, -1).split('|').map((c) => c.trim()))
        i++
      }
      // 번호·상태·날짜 칸은 줄바꿈 금지(nw). 3칸 넘는 표는 좁은 화면에서 행을 카드로 쌓는다(data-l = 머리글, D5·DESIGN.md)
      const head = rows[0] ?? []
      const nw = head.map(noWrapColumn)
      blocks.push(
        <table key={k} className={`md__table${head.length > 3 ? ' md__table--stack' : ''}`}><tbody>
          {rows.map((r, ri) => <tr key={ri}>{r.map((c, ci) => (ri === 0
            ? <th key={ci} className={nw[ci] ? 'md__nw' : undefined}>{inline(c, `${k}${ri}${ci}`, ctx)}</th>
            : <td key={ci} className={nw[ci] ? 'md__nw' : undefined} data-empty={c.trim() ? undefined : ''} data-l={(head[ci] ?? '').replace(/[*`_]/g, '').trim()}><span>{inline(c, `${k}${ri}${ci}`, ctx)}</span></td>))}</tr>)}
        </tbody></table>,
      )
      continue
    }
    if (l.startsWith('>')) {
      const body: string[] = []
      while (i < lines.length && lines[i].startsWith('>')) body.push(lines[i++].replace(/^>\s?/, ''))
      blocks.push(<blockquote key={k} className="md__quote">{body.map((b, bi) => <Fragment key={bi}>{inline(b, `${k}${bi}`, ctx)}{bi < body.length - 1 && <br />}</Fragment>)}</blockquote>)
      continue
    }
    if (/^\s*([-*]|\d+\.)\s+/.test(l)) {
      const items: string[] = []
      const ordered = /^\s*\d+\./.test(l)
      while (i < lines.length && /^\s*([-*]|\d+\.)\s+/.test(lines[i])) items.push(lines[i++].replace(/^\s*([-*]|\d+\.)\s+/, ''))
      const L = ordered ? 'ol' : 'ul'
      blocks.push(<L key={k} className="md__list">{items.map((it, ii) => <li key={ii}>{inline(it, `${k}${ii}`, ctx)}</li>)}</L>)
      continue
    }
    if (l.trim() === '') { i++; continue }
    const para: string[] = []
    while (i < lines.length && lines[i].trim() !== '' && !/^(#{1,4}\s|```|\||>|\s*([-*]|\d+\.)\s)/.test(lines[i])) para.push(lines[i++])
    blocks.push(<p key={k} className="md__p">{para.map((p, pi) => <Fragment key={pi}>{inline(p, `${k}${pi}`, ctx)}{pi < para.length - 1 && <br />}</Fragment>)}</p>)
  }
  return <div className="md">{blocks}</div>
}
