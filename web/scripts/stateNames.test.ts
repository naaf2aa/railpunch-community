// node --test scripts/stateNames.test.ts : 처음 다섯 번 상태 이름(12/12 UI 개편 ⑦, DESIGN 「처음 다섯 번은 이름을 붙인다」)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createStateNames, MODE_KEY, SEEN_KEY, shapeOf } from '../src/stateNames.ts'

const mem = (init: Record<string, string> = {}) => {
  const m = new Map(Object.entries(init))
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => { m.set(k, v) }, m }
}
const read = (p: string) => readFileSync(new URL(`../src/${p}`, import.meta.url), 'utf8')

test('한 번(앱이 앞에 나옴)에 상태마다 1, 다섯이면 다음 번부터 안 붙임, 같은 한 번 안에서는 떼지 않음', () => {
  const st = mem()
  const n = createStateNames(st)
  for (let visit = 1; visit <= 5; visit++) {
    assert.equal(n.shows('running'), true, `${visit}번째`)
    n.saw('running'); n.saw('running') // 목록과 대시보드에 같이 보여도 1
    n.saw('dispatching') // 나누는 중은 일하는 중에 함께 셈
    assert.equal(n.seen().running, visit)
    if (visit === 5) assert.equal(n.shows('running'), true) // 다섯이 된 그 한 번에는 그대로
    n.startVisit()
  }
  assert.equal(n.shows('running'), false)
  assert.equal(n.shows('dispatching'), false)
  assert.equal(n.shows('needs'), true) // 상태마다 따로
  assert.deepEqual(JSON.parse(st.m.get(SEEN_KEY)!), { running: 5 })
  n.saw('running'); assert.equal(n.seen().running, 5)
})

test('보이지 않은 상태는 세지 않음, 새 기기(저장 없음)는 처음부터', () => {
  const n = createStateNames(mem())
  n.saw('needs'); n.startVisit(); n.startVisit()
  assert.deepEqual(n.seen(), { needs: 1 })
  assert.equal(shapeOf('dispatching'), 'running')
  assert.equal(shapeOf('idle'), 'idle')
})

test('설정: 늘 보이기·보이지 않기는 셈과 상관없이, 처음 다섯 번을 다시 고르면 0부터', () => {
  const st = mem({ [SEEN_KEY]: JSON.stringify({ needs: 5, idle: 2 }) })
  const n = createStateNames(st)
  assert.equal(n.mode(), 'first5')
  assert.equal(n.shows('needs'), false)
  n.setMode('always'); assert.equal(n.shows('needs'), true); assert.equal(st.m.get(MODE_KEY), 'always')
  n.saw('idle'); assert.equal(n.seen().idle, 2) // 늘 보이기에서는 세지 않음
  n.setMode('never'); assert.equal(n.shows('running'), false)
  n.setMode('first5'); assert.deepEqual(n.seen(), {}); assert.equal(n.shows('needs'), true)
  assert.equal(createStateNames(mem({ [MODE_KEY]: 'never' })).mode(), 'never')
  assert.equal(createStateNames(mem({ [MODE_KEY]: 'x' })).mode(), 'first5')
  assert.equal(createStateNames(mem({ [SEEN_KEY]: '{oops' })).shows('needs'), true) // 망가진 값은 처음부터
  assert.equal(createStateNames(null).shows('needs'), true) // 저장소가 막혀도 돈다
})

test('붙는 자리: 목록 줄·대시보드 칸 줄 메타 맨 앞, 세션 머리줄 아이콘 오른쪽. 띠 건·나무·거르기에는 없음', () => {
  assert.match(read('Ticket.tsx'), /<span className="tk__meta">\n\s+<MetaStateName status=\{t\.status\} on=\{!stateUnknown\(t\)\} \/>\n\s+<Line/)
  assert.equal(read('DashFocusView.tsx').match(/<span className="frow__meta">\n\s+<MetaStateName status=\{t\.status\} on=\{!stateUnknown\(t\)\} group="frow__part" \/>/g)?.length, 2) // 대시보드 칸 줄은 이름과 「·」를 한 마디로(깎기 QA 사전 점검, 검토)
  assert.match(read('Detail.tsx'), /remote=\{!!t\.remote\} \/><HeadStateName status=\{t\.status\} on=\{!stateUnknown\(t\)\} \/><\/span>/)
  for (const f of ['Dashboard.tsx', 'SessionPick.tsx', 'App.tsx', 'Subagents.tsx', 'NeedBand.tsx']) assert.doesNotMatch(read(f), /StateName/, f)
  assert.doesNotMatch(read('DashFocusView.tsx').slice(read('DashFocusView.tsx').indexOf('fneed__icon')), /MetaStateName/) // 띠 건에는 없음
  const css = read('styles.css')
  assert.match(css, /\.stname \{ flex: none; font-size: 12px; font-weight: 600; color: var\(--ink\);/)
  assert.match(css, /\.stname--head \{ margin-left: 6px; font-size: 13px; font-weight: 400; color: var\(--ink-2\); \}/)
  // 설정 「일반」 seg 셋, 7개 언어
  assert.match(read('Settings.tsx'), /\[\['first5', 'settings\.stateNamesFirst5'\], \['always', 'settings\.stateNamesAlways'\], \['never', 'settings\.stateNamesNever'\]\]/)
  for (const l of ['ko', 'en', 'ja', 'zh-Hans', 'zh-Hant', 'es', 'fr']) {
    const s = JSON.parse(read(`i18n/${l}.json`)).settings
    for (const k of ['stateNames', 'stateNamesHint', 'stateNamesFirst5', 'stateNamesAlways', 'stateNamesNever']) assert.ok(s[k], `${l} ${k}`)
  }
})
