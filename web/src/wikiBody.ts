// 위키 노트 읽기를 다듬는 순수 함수들(W18, D5 위키 시안). 화면·i18n과 무관해 node 시험(scripts/wikiBody.test.ts)에서 돈다.

/** 노트 본문을 「앞부분 + 날짜 칸들(최신 먼저)」로 나눈다. 같은 제목이 이어 쓰이면 서버가
 *  `## 2026-12-05 14:55 · 쓴 세션` 머리로 날짜 칸을 붙인다(위키 이어 쓰기). */
export interface NoteParts { intro: string; sections: { head: string; body: string }[] }

const DATE_HEAD = /^##\s+(\d{4}-\d{2}-\d{2}\b.*)$/
const leaf = (title: string) => title.slice(title.lastIndexOf('/') + 1)
const same = (a: string, b: string) => a.trim().toLowerCase() === b.trim().toLowerCase()

/** 첫 내용 줄이 `# 노트 제목`이면 뺀다(제목은 화면 머리에 이미 있다) */
function dropTitle(lines: string[], title: string): string[] {
  const i = lines.findIndex((l) => l.trim() !== '')
  if (i < 0) return lines
  const h = /^#\s+(.*)$/.exec(lines[i])
  return h && same(h[1], leaf(title)) ? [...lines.slice(0, i), ...lines.slice(i + 1)] : lines
}

export function splitNote(body: string, title: string): NoteParts {
  let src = body.replace(/\r/g, '')
  if (src.startsWith('---\n')) { // 머리말은 Markdown도 숨기지만, 나누기 전에 떼어 둔다
    const end = src.indexOf('\n---', 4)
    if (end > 0) src = src.slice(end + 4)
  }
  const lines = dropTitle(src.split('\n'), title)
  const intro: string[] = []
  const sections: { head: string; lines: string[] }[] = []
  let inCode = false
  for (const l of lines) {
    if (l.startsWith('```')) inCode = !inCode
    const h = inCode ? null : DATE_HEAD.exec(l)
    if (h) sections.push({ head: h[1].trim(), lines: [] })
    else if (sections.length) sections[sections.length - 1].lines.push(l)
    else intro.push(l)
  }
  // 날짜 머리의 앞 16자(YYYY-MM-DD HH:MM)로 최신 먼저. 같으면 나중에 쓴 것이 먼저(쓴 순서를 뒤집는다)
  const order = sections.map((s, i) => ({ s, i }))
  order.sort((a, b) => b.s.head.slice(0, 16).localeCompare(a.s.head.slice(0, 16)) || b.i - a.i)
  return {
    intro: intro.join('\n').trim(),
    sections: order.map(({ s }) => ({ head: s.head, body: dropTitle(s.lines, title).join('\n').trim() })),
  }
}

/** 표에서 줄바꿈하면 안 되는 칸(번호·상태·날짜). 머리글 글자로 가린다. */
export function noWrapColumn(header: string): boolean {
  return /^(#|no\.?|id|번호|상태|날짜|일자|status|state|date|when|우선순위|순위)$/i.test(header.replace(/[*`_]/g, '').trim()) // i18n-ok
}

/** 찾기 조각을 줄마다 나누고, 줄 앞 마크다운 기호(- * # | > 1.)를 뗀 뒤 맞은 곳을 칠할 조각으로(W18b).
 *  서버 조각(S9)은 원문 그대로 오므로 화면에서만 다듬는다. 빈 줄은 뺀다. */
export function snippetLines(snippet: string, hits: [number, number][] | undefined): { text: string; hit: boolean }[][] {
  const cps = Array.from(snippet)
  const out: { text: string; hit: boolean }[][] = []
  let start = 0
  for (let i = 0; i <= cps.length; i++) {
    if (i < cps.length && cps[i] !== '\n') continue
    const line = cps.slice(start, i).join('')
    const lead = /^\s*(?:[-*>]\s+|#{1,6}\s+|\d+\.\s+|\|\s*)?/.exec(line)![0]
    const cut = start + Array.from(lead).length
    const body = cps.slice(cut, i).join('').replace(/\s*\|\s*$/, '')
    const local = (hits ?? []).filter(([a, b]) => a >= cut && b <= i).map(([a, b]) => [a - cut, b - cut] as [number, number])
    if (body.trim()) out.push(snippetParts(body, local))
    start = i + 1
  }
  return out
}

/** 찾기 조각을 맞은 곳과 아닌 곳으로 나눈다. hits는 유니코드 코드 포인트 단위 [시작, 끝)(서버 S9).
 *  잘못된 범위(겹침·밖)는 건너뛴다. */
export function snippetParts(snippet: string, hits: [number, number][] | undefined): { text: string; hit: boolean }[] {
  const cps = Array.from(snippet)
  const out: { text: string; hit: boolean }[] = []
  let at = 0
  for (const [a, b] of [...(hits ?? [])].sort((x, y) => x[0] - y[0])) {
    if (!(Number.isInteger(a) && Number.isInteger(b)) || a < at || b <= a || b > cps.length) continue
    if (a > at) out.push({ text: cps.slice(at, a).join(''), hit: false })
    out.push({ text: cps.slice(a, b).join(''), hit: true })
    at = b
  }
  if (at < cps.length) out.push({ text: cps.slice(at).join(''), hit: false })
  return out
}
