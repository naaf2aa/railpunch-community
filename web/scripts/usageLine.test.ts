import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { roundPct, usageFailHides, usageGroups, usageItems, usageTooOld, USAGE_KEEP_MS } from '../src/usageLine.ts'

const now = Date.parse('2026-12-12T10:00:00Z')
const H = 3600_000

test('사용량: 5시간 창이 있는 에이전트만, Claude 먼저, 쓴 %는 정수', () => {
  const out = { agents: [
    { agent: 'codex', windows: [{ kind: '7d', usedPct: 41.2, resetsAt: now + 50 * H }, { kind: '5h', usedPct: 35.5, resetsAt: now + H }] },
    { agent: 'claude', windows: [{ kind: '5h', usedPct: 62.4, resetsAt: now + 2 * H }] },
  ] }
  const it = usageItems(out, now)!
  assert.deepEqual(it.map((x) => [x.name, x.pct]), [['Claude', 62], ['Codex', 36]])
  assert.deepEqual(it[1].windows.map((w) => w.kind), ['5h', '7d'])
})

test('사용량: 값이 없거나 창이 없거나 이미 풀렸으면 칸을 숨긴다(null)', () => {
  assert.equal(usageItems(null, now), null)
  assert.equal(usageItems({ agents: [] }, now), null)
  assert.equal(usageItems({ agents: [{ agent: 'claude', windows: [{ kind: '7d', usedPct: 10, resetsAt: now - 1 }] }] }, now), null)
  assert.equal(usageItems({ agents: [{ agent: 'claude', windows: [{ kind: '5h', usedPct: 10, resetsAt: now - 1 }] }] }, now), null)
  assert.equal(usageItems({ agents: [{ agent: 'claude', windows: [], limitedUntil: now + H }] }, now), null) // 한도만 있으면 숫자 칸 없음
  assert.equal(usageItems({ agents: [{ agent: 'gemini', windows: [{ kind: '5h', usedPct: 1 }] }] }, now), null) // 모르는 에이전트
})

test('사용량: 5시간 창이 없고 7일 창만 있으면 7일 값을 「이번 주」 묶음에(12/13 Q14, Claude Ultra)', () => {
  const out = { agents: [
    { agent: 'claude', windows: [{ kind: '7d', usedPct: 34.4, resetsAt: now + 50 * H }] },
    { agent: 'codex', windows: [{ kind: '5h', usedPct: 12.2, resetsAt: now + H }, { kind: '7d', usedPct: 40 }] },
  ] }
  const it = usageItems(out, now)!
  assert.deepEqual(it.map((x) => [x.name, x.win, x.pct]), [['Claude', '7d', 34], ['Codex', '5h', 12]])
  assert.deepEqual(it[0].windows.map((w) => w.kind), ['7d'])
  assert.deepEqual(usageGroups(it).map((g) => [g.win, g.items.map((x) => x.name)]), [['5h', ['Codex']], ['7d', ['Claude']]])
  // 둘 다 5시간이면 묶음 하나(지금 그대로)
  const both = usageItems({ agents: [{ agent: 'claude', windows: [{ kind: '5h', usedPct: 1 }] }, { agent: 'codex', windows: [{ kind: '5h', usedPct: 2 }] }] }, now)!
  assert.deepEqual(usageGroups(both).map((g) => g.win), ['5h'])
  // 5시간 창이 풀렸고 7일 창이 남았으면 7일로
  assert.equal(usageItems({ agents: [{ agent: 'claude', windows: [{ kind: '5h', usedPct: 80, resetsAt: now - 1 }, { kind: '7d', usedPct: 20 }] }] }, now)![0].win, '7d')
})

test('사용량: 0%도 보이고, 범위 밖·이상한 값은 0~100으로', () => {
  assert.equal(usageItems({ agents: [{ agent: 'codex', windows: [{ kind: '5h', usedPct: 0 }] }] }, now)![0].pct, 0)
  assert.equal(roundPct(140), 100)
  assert.equal(roundPct(-3), 0)
  assert.equal(roundPct(NaN), 0)
  const lim = usageItems({ agents: [{ agent: 'claude', windows: [{ kind: '5h', usedPct: 100 }], limitedUntil: now + H }] }, now)![0]
  assert.equal(lim.limitedUntil, now + H)
  assert.equal(usageItems({ agents: [{ agent: 'claude', windows: [{ kind: '5h', usedPct: 100 }], limitedUntil: now - 1 }] }, now)![0].limitedUntil, undefined)
})

test('사용량 화면: 집계 줄 끝 한 칸, 툴팁·읽기 이름, 색 바꾸는 규칙 없음, 집중일 때만 받기', () => {
  const view = readFileSync(new URL('../src/DashFocusView.tsx', import.meta.url), 'utf8')
  const dash = readFileSync(new URL('../src/Dashboard.tsx', import.meta.url), 'utf8')
  const css = readFileSync(new URL('../src/styles.css', import.meta.url), 'utf8')
  assert.match(view, /\{usage && \(\s*<span className="fsum__use">/)
  assert.match(view, /role="img" title=\{tip\} aria-label=\{tip\}/)
  assert.match(view, /usageGroups\(usage\)/) // 「이번 5시간」·「이번 주」 묶음
  assert.match(view, /'dashboard\.usageWeek'/) // 이름 없는 span의 aria-label은 읽히지 않는다
  assert.match(dash, /useUsage\(focus \? liveToken : null\)/)
  assert.ok(!/fsum__use[^{]*\{[^}]*(danger|--red|color:)/.test(css), '사용량 칸에 색 규칙 없음')
  assert.ok(!/fsum__(use|n)--(hot|warn|high)/.test(css + view), '90% 이상 강조 없음')
})

test('사용량 받기 실패: 옛 서버(404)만 칸을 숨기고, 잠깐의 실패는 마지막 값을 둔다(12/13 A4)', () => {
  assert.equal(usageFailHides(404), true)
  assert.equal(usageFailHides(401), true) // 토큰 무효: 남긴 값이 뜻이 없다
  for (const st of [undefined, 0, 500, 502, 503]) assert.equal(usageFailHides(st), false, String(st))
  assert.equal(usageTooOld(now, now + USAGE_KEEP_MS), false)
  assert.equal(usageTooOld(now, now + USAGE_KEEP_MS + 1), true) // 서버 usageStale과 같은 6시간
  assert.equal(USAGE_KEEP_MS, 6 * H)
  const src = readFileSync(new URL('../src/useUsage.ts', import.meta.url), 'utf8')
  assert.match(src, /usageFailHides\(e instanceof ApiError \? e\.status : undefined\)/)
  assert.match(src, /useState<UsageOut \| null>\(\(\) => \(liveToken && last\?\.tk === liveToken \? last\.out : null\)\)/) // 다시 그려질 때 같은 토큰의 마지막 값으로 시작
  assert.match(src, /setOut\(last\?\.tk === liveToken \? last\.out : null\)/) // 토큰이 바뀌면 옛 토큰 값을 두지 않음
  assert.match(src, /usageTooOld\(last\.at, t\)/)
  assert.ok(!/\(\) => \{ if \(!dead\) setOut\(null\) \}/.test(src), '실패마다 칸을 지우던 꼴 없음')
})
