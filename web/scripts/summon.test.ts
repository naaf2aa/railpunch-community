// node --test scripts/summon.test.ts : ⌥Space 부르기 창 안 화면(#/summon, UI 개편 ⑤ 1차, DESIGN 「Mac: ⌥Space 부르기 창」·「구현 세부」)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { AGENT_NAME, cmdEnterAllows, errKey, exampleLines, keyAct, modeOf, previewParts, progressLine, rowAct, selAfterAnswer, visibleRows, wantsSummon, type KeyState } from '../src/summonRules.ts'

const read = (p: string) => readFileSync(new URL(`../src/${p}`, import.meta.url), 'utf8')
const S = (o: Partial<KeyState> = {}): KeyState => ({ sel: -1, rows: 2, chips: false, caretAtEnd: true, text: 'hi', ...o })

test('↵ 보내기, 한글 조합 중 ↵는 조합만(isComposing·keyCode 229), 빈 입력은 아무것도, ⇧↵ 줄바꿈', () => {
  assert.deepEqual(keyAct({ key: 'Enter' }, S()), { do: 'send' })
  assert.deepEqual(keyAct({ key: 'Enter', composing: true }, S()), { do: 'pass' })
  assert.deepEqual(keyAct({ key: 'Enter', keyCode: 229 }, S()), { do: 'pass' })
  assert.deepEqual(keyAct({ key: 'Enter' }, S({ text: '  ' })), { do: 'none' })
  assert.deepEqual(keyAct({ key: 'Enter', shift: true }, S()), { do: 'pass' })
})

test('↓↑ 고르기: 캐럿이 끝일 때만 내려가고, 맨 위에서 ↑면 입력칸, 끝에서 멈춤', () => {
  assert.deepEqual(keyAct({ key: 'ArrowDown' }, S()), { do: 'select', sel: 0 })
  assert.deepEqual(keyAct({ key: 'ArrowDown' }, S({ caretAtEnd: false })), { do: 'pass' })
  assert.deepEqual(keyAct({ key: 'ArrowDown' }, S({ rows: 0 })), { do: 'pass' })
  assert.deepEqual(keyAct({ key: 'ArrowDown' }, S({ sel: 1 })), { do: 'select', sel: 1 })
  assert.deepEqual(keyAct({ key: 'ArrowUp' }, S({ sel: 0 })), { do: 'select', sel: -1 })
  assert.deepEqual(keyAct({ key: 'ArrowUp' }, S()), { do: 'pass' })
})

test('⌘↵는 고른 줄만 허용, 고른 줄이 없으면 아무것도. 답한 뒤 다음 줄을 저절로 고르지 않음', () => {
  assert.deepEqual(keyAct({ key: 'Enter', meta: true }, S()), { do: 'none' })
  assert.deepEqual(keyAct({ key: 'Enter', meta: true }, S({ sel: 1 })), { do: 'allow', row: 1 })
  assert.equal(selAfterAnswer(), -1)
  assert.equal(cmdEnterAllows('permission'), true)
  assert.equal(cmdEnterAllows('gate'), false) // 중대 결정은 ⌘↵ 없음
  assert.equal(cmdEnterAllows('question'), false)
})

test('esc 차례: 칩 → 고름 → 닫기. ⇥ 칩, ⌘K 진행, ⌘W·⌥Space 닫기', () => {
  assert.deepEqual(keyAct({ key: 'Escape' }, S({ chips: true, sel: 0 })), { do: 'chips', open: false })
  assert.deepEqual(keyAct({ key: 'Escape' }, S({ sel: 0 })), { do: 'select', sel: -1 })
  assert.deepEqual(keyAct({ key: 'Escape' }, S()), { do: 'close' })
  assert.deepEqual(keyAct({ key: 'Tab' }, S()), { do: 'chips', open: true })
  assert.deepEqual(keyAct({ key: 'Tab' }, S({ easy: true })), { do: 'pass' }) // 이지: 고르기 없음, 기본 초점 이동
  assert.deepEqual(keyAct({ key: 'k', meta: true }, S()), { do: 'progress' })
  assert.deepEqual(keyAct({ key: 'w', meta: true }, S()), { do: 'close' })
  assert.deepEqual(keyAct({ key: ' ', alt: true }, S()), { do: 'close' })
  assert.deepEqual(keyAct({ key: 'a' }, S()), { do: 'pass' })
})

test('줄 단추·셋까지·모드', () => {
  assert.equal(rowAct('permission'), 'allowDeny'); assert.equal(rowAct('trust'), 'allowDeny')
  assert.equal(rowAct('question'), 'answer'); assert.equal(rowAct('ask'), 'answer')
  assert.equal(rowAct('gate'), 'touchId')
  // 비서 결정(decide)은 「답하기」, ⌘↵ 없음. Touch ID는 중대 결정(gate)만(DESIGN ui13 ⌥Space 3번 줄, 검토·검토)
  for (const easy of [true, false]) { assert.equal(rowAct('decide', { easy }), 'answer'); assert.equal(cmdEnterAllows('decide', { easy }), false); assert.equal(cmdEnterAllows('gate', { easy }), false) }
  // 이지 줄은 API로 바로 답함: reqId 없는 폴더 믿기·Codex 훅·화면 짐작(manual)은 서버 409라 「답하기」(세션 열기), ⌘↵도 없음
  assert.equal(rowAct('permission', { easy: true, reqId: 'r1' }), 'allowDeny')
  for (const o of [{ easy: true, reqId: 'r1', manual: true }, { easy: true }]) assert.equal(rowAct('permission', o), 'answer')
  assert.equal(rowAct('trust', { easy: true, reqId: 'r1' }), 'answer'); assert.equal(rowAct('hooks', { easy: true }), 'answer')
  assert.equal(cmdEnterAllows('trust', { easy: true }), false)
  assert.equal(rowAct('trust', { reqId: '' }), 'allowDeny') // 일반은 answerAll 길 그대로
  assert.deepEqual(visibleRows([1, 2, 3, 4, 5]), { shown: [1, 2, 3], more: 2 })
  assert.equal(modeOf('easy', false, true), 'easy'); assert.equal(modeOf(null, false, true), 'normal'); assert.equal(modeOf('easy', true, true), 'normal')
  // 이지 스위치가 꺼진 판(1.4.0): rp.mode=easy가 저장돼 있어도 일반(⌥Space 창이 앱에 보내는 mode도 normal)
  assert.equal(modeOf('easy', false, false), 'normal'); assert.equal(modeOf('easy'), 'easy') /* 1.4.1 줄 빌드 값은 켬(features.ts) */
  assert.equal(wantsSummon('#/summon'), true); assert.equal(wantsSummon('#/summon?fail=1'), true); assert.equal(wantsSummon('#/x'), false)
})

test('미리보기 문장: 에이전트 이름만 굵게, 검토자가 없으면 짧은 틀, 칸이 모자라면 줄 없음', () => {
  const T = { start: '{project}에서 {agent}로 시작합니다', review: '{project}에서 {agent}로 시작하고, 끝나면 {reviewer}가 검토합니다' }
  assert.deepEqual(previewParts({ projectName: 'shop-app', agent: 'claude', reviewer: 'codex' }, T), [
    { text: 'shop-app' }, { text: '에서 ' }, { text: 'Claude', strong: true }, { text: '로 시작하고, 끝나면 ' }, { text: 'Codex', strong: true }, { text: '가 검토합니다' }])
  assert.equal(previewParts({ projectName: 'a', agent: 'codex' }, T)!.map((p) => p.text).join(''), 'a에서 Codex로 시작합니다')
  assert.equal(previewParts({ agent: 'codex' }, T), null)
  // reason default(글에 단서 없음, 기본 프로젝트를 넣었을 뿐)면 이름 대신 「비서가 고르는 곳」·「알아서 고르는 곳」, hint·옛 서버(reason 없음)는 이름
  assert.equal(previewParts({ projectName: 'default', agent: 'claude', reason: { code: 'default' } }, T, '비서가 고르는 곳')!.map((p) => p.text).join(''), '비서가 고르는 곳에서 Claude로 시작합니다')
  assert.equal(previewParts({ projectName: 'blog', agent: 'claude', reason: { code: 'hint' } }, T, '비서가 고르는 곳')!.map((p) => p.text).join(''), 'blog에서 Claude로 시작합니다')
  assert.equal(previewParts({ projectName: 'blog', agent: 'claude' }, T, '비서가 고르는 곳')!.map((p) => p.text).join(''), 'blog에서 Claude로 시작합니다')
  assert.match(read('Summon.tsx'), /easy \? tr\('summon\.previewAutoEasy'\) : tr\('summon\.previewAutoNormal'\)/)
  // 다른 언어는 장소 전치사 틀이라 「프로젝트」 낱말로: en 전체 문장
  const en = JSON.parse(read('i18n/en.json')).summon
  assert.equal(previewParts({ projectName: 'default', agent: 'claude', reviewer: 'codex', reason: { code: 'default' } }, { start: en.previewStart, review: en.previewReview }, en.previewAutoEasy)!.map((p) => p.text).join(''), 'Starts in the project the assistant picks with Claude, then Codex reviews it')
})

test('조사 고정 틀의 까닭: 에이전트 이름은 Claude·Codex뿐(둘 다 받침 없음, 「로」·「가」 고정)', () => {
  assert.deepEqual(Object.values(AGENT_NAME), ['Claude', 'Codex'])
  assert.equal(JSON.parse(read('i18n/ko.json')).summon.cardWorking, '{agent}가 일하는 중')
})

test('진행 줄: 이름 둘까지 + 그 밖에', () => {
  const tr = { working: (n: number) => `일하는 중 ${n}`, more: (n: number) => `그 밖에 ${n}` }
  assert.equal(progressLine(4, ['Codex가 검토 중', 'Claude가 글 고치는 중', 'x'], tr), '일하는 중 4 · Codex가 검토 중, Claude가 글 고치는 중, 그 밖에 2')
  assert.equal(progressLine(1, ['a'], tr), '일하는 중 1 · a')
  assert.equal(progressLine(0, [], tr), null)
  assert.equal(progressLine(3, ['a', 'b', 'c'], { ...tr, sep: '、' }), '일하는 중 3 · a、b、그 밖에 1')
})

test('화면: 실패 줄 assertive·미리보기 polite·창 이름, 앱 메시지, 닫을 때 글 남김(보내면 비움), API 길', () => {
  const s = read('Summon.tsx')
  assert.match(s, /className="summon__fail" role="alert"/)
  assert.match(s, /className="summon__live" aria-live="polite"/)
  assert.match(s, /aria-label=\{tr\('summon\.windowName'\)\}/)
  for (const m of ['summonClose', 'summonSize', 'summonProgress', 'summonOpen', 'summonDecide', 'summonSent']) assert.match(s, new RegExp(`type: '${m}'`), m)
  assert.match(s, /'\/api\/dispatch\/preview'/)
  assert.match(s, /'\/api\/easy\/message'/)
  assert.match(s, /'\/api\/easy\/today'/)
  assert.doesNotMatch(s.slice(s.indexOf('const close ='), s.indexOf('const send =')), /setText/) // 닫기는 글을 지우지 않음
  assert.match(s, /setText\(''\); setChips\(false\)/)
  assert.match(read('App.tsx'), /if \(wantsSummon\(location\.hash\)\)/)
  // 이지 모드는 ⇥ 고르기 없음(비서가 고름, 12/12 개발총괄): 일반 「보낼 곳」 줄에만 ⇥ 바꾸기(바닥 줄에서 옮김, DESIGN 7c93e38)
  assert.doesNotMatch(s, /className="summon__key" aria-pressed=\{chips\}/)
  assert.match(s, /<button type="button" className="summon__hint summon__progBtn" aria-pressed=\{chips\} onClick=\{\(\) => setChips\(\(c\) => !c\)\}><kbd>⇥<\/kbd> \{tr\('summon\.change'\)\}<\/button>/)
  assert.match(s, /chips, caretAtEnd, text, easy, canSwitch: EASY_ENABLED \}\)/)
  const css = read('styles.css')
  assert.match(css, /\.summon__row \{ display: flex; align-items: center; gap: 8px; min-height: 44px; padding: 0 16px 0 0; \}/)
  assert.match(css, /\.summon__lead \{ flex: none; width: 52px;/)
  // ui33(12/13): 입력 56·초점 고리 없음, 확인할 것 52, 진행 48 paper-2, 바닥 40 steel, 입력과 미리보기·칩 사이 선
  assert.match(css, /\.summon__input \{[^}]*min-height: 56px; padding-top: 15px; padding-bottom: 15px;/)
  assert.match(css, /\.summon__text:focus-visible \{ box-shadow: none; \}/)
  assert.match(css, /\.summon__ask \{[^}]*min-height: 52px;/)
  assert.match(css, /\.summon__prog \{ min-height: 48px; background: var\(--paper-2\);/)
  assert.match(css, /\.summon__preview \{ border-top: 1px solid var\(--steel-2\); \}/)
  assert.match(css, /\.summon__chips \{[^}]*border-top: 1px solid var\(--steel-2\)/)
  assert.match(css, /\.summon__text \{[^}]*font: 400 18px\/26px var\(--font\)/)
  assert.match(css, /\.summon__foot \{[^}]*height: 40px; padding: 0 16px 0 60px; background: var\(--steel\); border-top: 1px solid var\(--steel-2\)/)
  assert.match(css, /\.summon__ask \{ background: var\(--paper-2\)/)
  // 고른 줄은 paper-2 + 안쪽 1px 잉크 고리, 키보드 초점은 2px 한 겹(겹 고리는 28 버튼과 2.5px만 떨어져 붙어 보였다)(왼쪽 굵은 선 금지, 12/13 검토 B4)
  assert.match(css, /\.summon__ask--on \{ background: var\(--paper-2\); box-shadow: inset 0 0 0 1px var\(--ink\); \}/)
  assert.match(css, /\.summon__ask:focus-visible \{ box-shadow: inset 0 0 0 2px var\(--ink\); \}/)
  assert.doesNotMatch(css, /\.summon__ask--on:focus-visible/)
  assert.doesNotMatch(css, /\.summon__ask--on \{[^}]*inset 2px 0 0/)
})

test('문구 7개 언어: easy.*·summon.*, en stateNamesHint 고침', () => {
  const ko = JSON.parse(read('i18n/ko.json'))
  for (const l of ['en', 'ja', 'zh-Hans', 'zh-Hant', 'es', 'fr']) {
    const j = JSON.parse(read(`i18n/${l}.json`))
    for (const g of ['easy', 'summon']) for (const k of Object.keys(ko[g])) assert.ok(j[g]?.[k], `${l} ${g}.${k}`)
  }
  assert.equal(ko.easy.name, '차장')
  assert.equal(JSON.parse(read('i18n/en.json')).settings.stateNamesHint, 'Shows the name next to status icons. Choose “First 5 times” again to start over')
  assert.equal(ko.summon.unreachable, 'Mac의 Railpunch에 닿지 않습니다')
  // 「확인 필요 N」은 상태 이름(ticket.needsYou)과 같은 낱말
  for (const l of ['ko', 'en', 'ja', 'zh-Hans', 'zh-Hant', 'es', 'fr']) { const j = JSON.parse(read(`i18n/${l}.json`)); assert.equal(j.summon.needsYouN, `${j.ticket.needsYou} {n}`, l) }
})

test('서버 거절 까닭: 자주 나오는 code는 웹 문구 키, 코드 없는 409는 「지나간·화면에서 답할」 요청, 모르는 것은 null(서버 글)', () => {
  assert.equal(errKey(429, 'busy'), 'busy')
  assert.equal(errKey(409, 'decide-pending'), 'decidePending')
  assert.equal(errKey(409, 'answered'), 'answered')
  assert.equal(errKey(503, 'no-agent'), 'noAgent'); assert.equal(errKey(503, 'start-failed'), 'startFailed')
  assert.equal(errKey(400, 'bad-text'), 'badText')
  assert.equal(errKey(409), 'stale')
  assert.equal(errKey(402, 'license'), 'license'); assert.equal(errKey(402), 'license')
  assert.equal(errKey(500, 'weird'), null)
  const ko = JSON.parse(read('i18n/ko.json'))
  for (const l of ['en', 'ja', 'zh-Hans', 'zh-Hant', 'es', 'fr']) { const j = JSON.parse(read(`i18n/${l}.json`)); for (const k of Object.keys(ko.summon.err)) assert.ok(j.summon.err[k], `${l} ${k}`) }
  assert.match(read('Summon.tsx'), /setFailed\(e instanceof ApiError \? errLine\(e\) : true\)/)
  assert.match(read('Summon.tsx'), /k === 'badText' \? tr\('peerSend\.err_tooLong'\)/) // 4000자 한도는 있는 문장
  assert.match(ko.summon.err.license, /라이선스/)
  const css = read('styles.css')
  assert.match(css, /\.summon__examples li \+ li \{ border-top: 1px solid var\(--steel-2\); \}/)
  assert.match(css, /\.summon__example:focus-visible \{ box-shadow: inset 0 0 0 2px var\(--ink\); \}/)
})

test('예시 줄: 서버 예시는 종류 틀에 이름(셋까지, 모르는 종류·이름 없음은 뺌), 비면 고정 문장 셋. 이지·빈 입력·줄 없음일 때만', () => {
  const tr = { kind: (k: string, p: string) => `${k}:${p}`, fixed: ['a', 'b', 'c', 'd'] }
  assert.deepEqual(exampleLines([{ kind: 'fix', projectName: 'crm' }, { kind: 'review', project: 'blog' }, { kind: 'summary', projectName: 'x' }, { kind: 'fix', projectName: 'y' }], tr), ['fix:crm', 'review:blog', 'summary:x'])
  assert.deepEqual(exampleLines([{ kind: 'nope' as 'fix', projectName: 'z' }, { kind: 'fix' }], tr), ['a', 'b', 'c'])
  assert.deepEqual(exampleLines(null, tr), ['a', 'b', 'c'])
  const s = read('Summon.tsx')
  assert.match(s, /'\/api\/easy\/examples'/)
  // 예시 줄은 단추(⇥로 닿고 ↵로 누름), 누르면 입력칸에 넣고 초점만(보내지 않음), 단추 위 ↵·Space는 창 키로 막지 않음
  assert.match(s, /<button type="button" className="summon__row summon__example" onClick=\{\(\) => \{ setText\(x\); inputRef\.current\?\.focus\(\) \}\}>/)
  assert.match(s, /if \(e\.target !== inputRef\.current && \(e\.key === 'Enter' \|\| e\.key === ' '\) && !e\.metaKey && !e\.altKey\) return/)
  assert.match(s, /const showExamples = easy && !off && !text\.trim\(\) && rows\.length === 0 && working\.length === 0/)
  for (const l of ['ko', 'en', 'ja', 'zh-Hans', 'zh-Hant', 'es', 'fr']) {
    const e = JSON.parse(read(`i18n/${l}.json`)).easy.example
    for (const k of ['fix', 'review', 'summary']) assert.match(e[k], /\{project\}/, `${l} ${k}`)
    for (const k of ['title', 'fixed1', 'fixed2', 'fixed3']) assert.ok(e[k], `${l} ${k}`)
  }
  assert.match(JSON.parse(read('i18n/ko.json')).easy.example.fix, /^\{project\}에서 /) // 이름 뒤는 받침과 상관없는 「에서」만
})

test('확인할 것 줄 aria: ul listbox · li option(aria-selected) · 「그 밖에」는 presentation', () => {
  const s = read('Summon.tsx')
  assert.match(s, /<ul className="summon__asks" role="listbox"/)
  assert.match(s, /<li key=\{r\.key\} role="option" data-row=\{i\}/)
  assert.match(s, /aria-selected=\{on\}/)
  assert.match(s, /className="summon__more" role="presentation"/)
})

test('이지 비서 세션(kind assistant): 자세히 보기의 보관·지우기와 목록 메뉴를 숨긴다(서버 409 assistant, R-726 F1)', () => {
  const live = readFileSync(new URL('../src/live.ts', import.meta.url), 'utf8')
  assert.match(live, /  kind\?: string\n/)
  assert.match(live, /assistant: s\.kind === 'assistant' \|\| undefined,/)
  assert.match(read('Life.tsx'), /const noKeep = viaHidden\(liveToken === RTC, t\.mac\) \|\| !!t\.assistant/)
  assert.equal(read('App.tsx').match(/hidden: viaHidden\(liveToken === RTC, t\.mac\) \|\| !!t\.assistant, disabled: !live/g)?.length, 2)
})

test('⑤ ⌘K 진행 보기(일반): 메뉴바 앱이 전용 창을 ?view=dash로 열면 대시보드로 열고 주소에서 지운다', () => {
  const app = read('App.tsx')
  assert.match(app, /const v = u\.searchParams\.get\('view'\)/)
  assert.match(app, /u\.searchParams\.delete\('view'\)/)
  assert.match(app, /return v === 'dash' \? 'dash' : null/)
  assert.match(app, /settingsFocus !== null \? 'settings' : viewFocus \?\? \(/)
  // 앱 쪽(mac Summon.swift)이 보내는 꼴과 같은 낱말
  const swift = readFileSync(new URL('../../mac/Sources/RailpunchBar/Summon.swift', import.meta.url), 'utf8')
  assert.match(swift, /query: Feature\.easyEnabled && \(body\["mode"\] as\? String\) == "easy" \? nil : "view=dash"/)   // 이지는 1.4.1(Feature.easyEnabled, 12/13 easy-140)
  for (const t of ['summonClose', 'summonSize', 'summonSent', 'summonOpen', 'summonProgress', 'summonDecide']) assert.ok(swift.includes(`case "${t}":`), t)
  assert.ok(swift.includes('window.rpSummon && window.rpSummon.shown()'))
})

test('⑤ 이지 연결(R-317과 맞춤): 이지 summonOpen은 전용 창 /?ask=<id>, 앱은 window.rpHotkey에 지금 단축키 글(끄기·실패면 빈 글)', () => {
  const swift = readFileSync(new URL('../../mac/Sources/RailpunchBar/Summon.swift', import.meta.url), 'utf8')
  const ww = readFileSync(new URL('../../mac/Sources/RailpunchBar/WebWindow.swift', import.meta.url), 'utf8')
  assert.match(swift, /if Feature\.easyEnabled && \(body\["mode"\] as\? String\) == "easy" \{ WebWindow\.shared\.show\(path: "\/", query: "ask=\\\(id\)"\) \}/)
  // 이지 스위치(1.4.0 끔·1.4.1 켬): 메뉴바 Feature.easyEnabled(웹 features.ts EASY_ENABLED와 같은 뜻)
  const api = readFileSync(new URL('../../mac/Sources/RailpunchBar/API.swift', import.meta.url), 'utf8')
  assert.match(api, /enum Feature \{\n    static let easyEnabled = (true|false)\n\}/)
  assert.match(swift, /return k == \.off \|\| failed != nil \? "" : k\.title/)
  for (const k of ['"⌥Space"', '"⌃⌥Space"', '"⇧⌥Space"']) assert.ok(swift.includes(`: ${k}`), k)
  assert.match(ww, /window\.rpHotkey = '\\\(HotKey\.shared\.label\)';", injectionTime: \.atDocumentStart/)
})

test('전용 창이 앞이면 부르기 창 단축키는 창 안 새 요청만(1.4.0, 사용자 12/13)', () => {
  const swift = readFileSync(new URL('../../mac/Sources/RailpunchBar/Summon.swift', import.meta.url), 'utf8')
  const ww = readFileSync(new URL('../../mac/Sources/RailpunchBar/WebWindow.swift', import.meta.url), 'utf8')
  const bar = readFileSync(new URL('../../mac/Sources/RailpunchBar/StatusBar.swift', import.meta.url), 'utf8')
  assert.match(bar, /HotKey\.shared\.onPress = \{ SummonPanel\.shared\.hotkeyPressed\(\) \}/)
  assert.match(swift, /guard WebWindow\.shared\.isFront else \{ toggle\(\); return \}\n\s*WebWindow\.shared\.newRequest \{ ok in if !ok \{ SummonPanel\.shared\.toggle\(\) \} \}/)
  assert.match(ww, /var isFront: Bool \{ NSApp\.isActive && window\?\.isKeyWindow == true \}/)
  assert.match(ww, /evaluateJavaScript\("window\.rpNewRequest \? window\.rpNewRequest\(\) === true : false"\)/)
  // 웹: 앱이 부르는 함수는 keydown과 같은 setComposing(true)(둘 다 와도 한 번), 화면이 내려가면 지운다
  const app = read('App.tsx')
  assert.match(app, /w\.rpNewRequest = \(\) => \{ setComposing\(true\); return true \}/)
  assert.match(app, /delete w\.rpNewRequest/)
  assert.match(app, /if \(e\.altKey && e\.code === 'Space'\) \{\n\s*e\.preventDefault\(\)\n\s*setComposing\(true\)/)
})

test('부르기 창 .btn--sm은 패널 폭 640에서도 28(760px 아래 미디어 36을 덮음, R-58)', () => {
  assert.match(read('styles.css'), /\.summon \.btn--sm \{ min-height: 28px; \}/)
})

// ⌥Space 처음 안내 카드(DESIGN ui34, 1.4.0 일반 기능): 조건·끝냄(서버 prefs summonTip {done}, 검토)·차례·문구
test('처음 안내 조건: 앱 창 + 단축키 등록 + 새 서버가 안 끝냄 + 새 요청 보낸 뒤 + 다른 것이 없을 때만', async () => {
  const { wantSummonTip, hotkeySpoken } = await import('../src/summonTipRules.ts')
  const ok = { app: true, hotkey: '⌥Space', done: false as boolean | undefined, sent: true, busy: false }
  assert.equal(wantSummonTip(ok), true)
  assert.equal(wantSummonTip({ ...ok, app: false }), false) // 브라우저·휴대폰
  assert.equal(wantSummonTip({ ...ok, hotkey: undefined }), false) // 옛 메뉴바 앱(rpHotkey 없음)
  assert.equal(wantSummonTip({ ...ok, hotkey: '' }), false) // 단축키 끔·등록 실패
  assert.equal(wantSummonTip({ ...ok, done: undefined }), false) // 옛 서버(칸 없음)·아직 못 읽음
  assert.equal(wantSummonTip({ ...ok, done: true }), false)
  assert.equal(wantSummonTip({ ...ok, sent: false }), false)
  assert.equal(wantSummonTip({ ...ok, busy: true }), false)
  assert.equal(hotkeySpoken('⌥Space'), 'Option Space')
  assert.equal(hotkeySpoken('⌃⌥Space'), 'Control Option Space')
  assert.equal(hotkeySpoken('⇧⌘K'), 'Shift Command K')
})

test('처음 안내 연결: 끝냄은 done:true만, 옛 서버면 PATCH 없음, 부르기 창 shown 때 적음, 카드 차례·초점', () => {
  const app = read('App.tsx'), summon = read('Summon.tsx'), card = read('SummonTip.tsx'), css = read('styles.css')
  // 차례: 업데이트 카드 → 이 안내 → 디스패처 제안, 둘러보기·설치 도우미·환영·요청 창이 떠 있으면 띄우지 않음
  assert.match(app, /busy: !!upd \|\| tourGate === 'on' \|\| setupOpen \|\| install \|\| welcomeNow \|\| composing/)
  assert.match(app, /\{promo && !newProj && !upd && !addHome && !tipOn && \(/)
  assert.match(app, /onOpen=\{setSetupOpen\}/)
  // 새 요청을 보내 세션이 생기면(이 Mac·다른 Mac)
  assert.match(app, /setSelected\(id\); setTipSent\(true\)/)
  assert.match(app, /setView\('work'\); setTipSent\(true\)/)
  // 칸이 없으면(옛 서버) undefined로 두어 띄우지 않음, 닫으면 done:true만 보냄
  assert.match(app, /if \(!p\.summonTip\) setTipDone\(undefined\)/)
  assert.match(app, /api\.systemPrefs\(liveToken!, \{ summonTip: \{ done: true \} \}\)/)
  assert.doesNotMatch(app + summon, /summonTip: \{ done: false \}|summonTip: null/)
  // 부르기 창: shown 때(열릴 때가 아니라) 적고, 옛 서버면 적지 않음, 다른 창에는 storage 표시로
  assert.match(summon, /inputRef\.current\?\.focus\(\); markTip\(\) \}/)
  assert.match(summon, /if \(!p\.summonTip\) return/)
  assert.match(app, /e\.key === SUMMON_TIP_SEEN && e\.newValue\) tipFade\(\)/)
  // 카드: region·초점 안 옮김(autoFocus 없음)·Esc 없음, 키 칩 읽기 이름
  assert.match(card, /role="region" aria-label=\{title\}/)
  assert.doesNotMatch(card, /autoFocus|\.focus\(|Escape/)
  assert.match(card, /<kbd className="stip__key" aria-label=\{hotkeySpoken\(hotkey\)\}>/)
  assert.match(css, /\.stip--out \{ opacity: 0; transition: opacity 120ms/)
  assert.match(css, /body:has\(\[aria-modal="true"\]\) \.stip \{ visibility: hidden; \}/)
})

test('처음 안내 문구 7개 언어: 키 다섯, 제목은 라틴 30자 안', () => {
  for (const l of ['ko', 'en', 'es', 'fr', 'ja', 'zh-Hans', 'zh-Hant']) {
    const t = JSON.parse(read(`i18n/${l}.json`)).summonTip
    assert.deepEqual(Object.keys(t), ['title', 'body', 'where', 'ok', 'close'], l)
    if (['en', 'es', 'fr'].includes(l)) assert.ok(t.title.length <= 30, `${l} ${t.title}`)
  }
  assert.equal(JSON.parse(read('i18n/ko.json')).summonTip.title, '어디서든 새 요청')
  assert.equal(JSON.parse(read('i18n/en.json')).summonTip.ok, 'Got it')
})

test('A15 부르기 창 다크: 미리 불러 둔 화면도 다른 창에서 바꾼 테마를 따르고, 창 틀은 웹 테마를 따른다(12/13)', () => {
  const th = read('theme.ts')
  assert.match(th, /if \(root\.dataset\.theme !== resolvedTheme\(\)\) apply\(\)/)
  assert.match(th, /const again = \(\) => syncTheme\(\)/)   // 「시스템」일 때만이 아니라 늘
  assert.match(th, /window\.addEventListener\('storage', \(e\) => \{ if \(e\.key === THEME_KEY \|\| e\.key === null\) apply\(\) \}\)/)
  const s = read('Summon.tsx')
  assert.match(s, /const shown = useCallback\(\(\) => \{ tell\(\); syncTheme\(\);/)   // 보일 때마다 지금 설정을 앱에 먼저(고정된 패널 모양을 풀어야 「시스템」 복귀를 알아챔, 검토 ①)
  assert.match(s, /postApp\(\{ type: 'summonTheme', theme: p === 'system' \? 'system' : resolvedTheme\(\) \}\)/)
  assert.match(s, /window\.addEventListener\('rp-theme', tell\)/)
  const swift = readFileSync(new URL('../../mac/Sources/RailpunchBar/Summon.swift', import.meta.url), 'utf8')
  assert.ok(swift.includes('case "summonTheme":'))
  assert.ok(swift.includes('panel?.appearance = theme.appearance'))
  assert.ok(swift.includes('WebWindow.shared.syncBrightness(theme)'))
  const colors = readFileSync(new URL('../../mac/Sources/RailpunchBar/PaperTickets.swift', import.meta.url), 'utf8')
  for (const line of ['case .dark: return NSAppearance(named: .darkAqua)', 'case .light: return NSAppearance(named: .aqua)', 'case .system: return nil']) assert.ok(colors.includes(line))
})

test('Mac 첫 프레임은 이전 모습 설정과 무관하게 PaperTickets', () => {
  const mac = (f: string) => readFileSync(new URL(`../../mac/Sources/RailpunchBar/${f}.swift`, import.meta.url), 'utf8')
  const ww = mac('WebWindow'), swift = mac('Summon'), colors = mac('PaperTickets')
  assert.doesNotMatch(ww + swift + colors, /rp\.look|AppLook/)
  assert.ok(ww.includes('view.underPageBackgroundColor = paper'))
  assert.ok(ww.includes('view.window?.backgroundColor = paper'))
  assert.ok(ww.includes('private var brightness = PaperTickets.preference'))
  assert.ok(swift.includes('let c = PaperTickets.ticket(dark: dark)'))
  assert.ok(swift.includes('p.appearance = PaperTickets.preference.appearance'))
  for (const value of ['0xefece3', '0x14130f', '0x3b372e', '0x1e1c17', '0xd9d3c3', '0xfbfaf5']) assert.ok(colors.includes(value), value)
})

import { summonModeOf, SUMMON_MODE_KEY } from '../src/summonRules.ts'
test('창 안 이지·일반 전환·받는 곳 줄(DESIGN 7c93e38·sm2b)', () => {
  const s = readFileSync(new URL('../src/Summon.tsx', import.meta.url), 'utf8')
  // 기억한 값 > 앱 모드, 모르는 값은 앱 모드, 이지가 꺼진 판은 늘 앱 모드
  assert.equal(SUMMON_MODE_KEY, 'rp.summonMode')
  assert.equal(summonModeOf(null, 'easy', true), 'easy')
  assert.equal(summonModeOf('normal', 'easy', true), 'normal')
  assert.equal(summonModeOf('easy', 'normal', true), 'easy')
  assert.equal(summonModeOf('x', 'normal', true), 'normal')
  assert.equal(summonModeOf('easy', 'normal', false), 'normal')
  // ⌘E: 입력칸 초점에서도 먼저 받아 막음(「선택 영역으로 찾기」), 꺼진 판은 그대로
  const st = { sel: -1, rows: 0, chips: false, caretAtEnd: true, text: 'abc', easy: true }
  assert.deepEqual(keyAct({ key: 'e', meta: true }, { ...st, canSwitch: true }), { do: 'switch' })
  assert.deepEqual(keyAct({ key: 'E', meta: true }, { ...st, canSwitch: true }), { do: 'switch' })
  assert.deepEqual(keyAct({ key: 'e', meta: true }, { ...st, canSwitch: false }), { do: 'pass' })
  assert.deepEqual(keyAct({ key: 'e' }, { ...st, canSwitch: true }), { do: 'pass' })
  assert.deepEqual(keyAct({ key: 'ㄷ', keyCode: 69, meta: true }, { ...st, canSwitch: true }), { do: 'switch' }) // 한글 자판
  assert.match(s, /else if \(a\.do === 'switch'\) switchMode\(easy \? 'normal' : 'easy'\)/)
  // 이 창의 꼴·받는 곳만(앱 메시지 mode는 앱 모드 그대로: ⌘K 진행 보기는 앱 모드 화면)
  assert.match(s, /const sm = summonModeOf\(saved, mode, EASY_ENABLED\)\n  const easy = sm === 'easy'/)
  assert.match(s, /postApp\(\{ type: 'summonProgress', mode \}\)/)
  // 받는 곳 줄: 이지 「받는 곳 · 차장 · 지금 대화에 이어서」(대화 없으면 「새 대화로」), 일반 「보낼 곳」 칩 셋(고른 값 > 미리보기 > 알아서)
  assert.match(s, /\{tr\('summon\.toLabel'\)\} · <strong>\{tr\('easy\.name'\)\}<\/strong> · \{today\?\.chat === false \? tr\('summon\.toNew'\) : tr\('summon\.toContinue'\)\}/)
  assert.match(s, /const destProject = pick\.project !== 'auto' \? projects\.find\(\(p\) => p\.id === pick\.project\)\?\.name \?\? tr\('summon\.auto'\) : preview\?\.projectName \|\| tr\('summon\.auto'\)/)
  assert.match(s, /<span className="summon__dchip summon__dchip--fixed">\{tr\('summon\.newSession'\)\}<\/span>/) // 고정 글 꼴
  assert.match(s, /postApp\(\{ type: 'summonOpen', id: r\.sessionId, mode: sm \}\)/) // 「답하기」는 창 모드의 화면으로
})
