// node --test scripts/easy.test.ts : Mac 이지 화면(UI 개편 ⑤ 12/20, DESIGN 「Mac·iPad 이지 화면」·「② 대화」·「차장 캐릭터 자리」)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, existsSync, readdirSync } from 'node:fs'
import { modeOf } from '../src/summonRules.ts'
import { actLine, nameAssistant, busyCount, greetingOf, phoneAct, PHONE_SHOWN, wantModeAsk, boldParts, cardLines, cardSay, cardStatus, charSrc, composeKey, hasMotion, MOTION_MS, BREATHE_MS, PLATE_BOX, decideButtons, headLine, mergeChat, pickFace, restLine, reviewAct, showEasy, steps, type CardWords, type EasyChat } from '../src/easyRules.ts'

const read = (p: string) => readFileSync(new URL(`../src/${p}`, import.meta.url), 'utf8')
const W: CardWords = { working: (a) => `${a}가 일하는 중`, waiting: (a) => `${a}가 답을 기다리는 중`, queuedAhead: (n) => `앞의 일 ${n}개`, queuedSoon: '곧', done: '끝났습니다', failed: '실패', stopped: '멈춤' }

test('그림 길(1.4.1 펜 선, brand 빌드가 뽑음): 모두 정면, 멈춘 그림 @1x·@2x png(s·m·l)·움직임 @2x apng(l·m만), 일곱 표정·다크 모두 있음, 동작 길이는 timing.json과 같음', () => {
  assert.equal(charSrc('ask', 'm', false), '/character/pen/chajang-ask-front-m@1x.png')
  assert.equal(charSrc('work', 's', true, 'still', 2), '/character/pen/chajang-work-front-s-dark@2x.png')
  assert.equal(charSrc('listen', 'l', false, 'motion'), '/character/pen/chajang-listen-front-l@2x.apng')
  assert.equal(charSrc('ask', 's', true, 'motion'), '/character/pen/chajang-ask-front-s-dark@2x.png') // s는 움직임 그림이 없어 @2x 멈춘 그림
  assert.deepEqual(PLATE_BOX, { s: { w: 36, h: 32 }, m: { w: 72, h: 64 }, l: { w: 120, h: 150 } })
  assert.equal(hasMotion('s'), false); assert.equal(hasMotion('m'), true); assert.equal(hasMotion('l'), true)
  for (const f of ['base', 'listen', 'work', 'ask', 'done', 'handoff', 'rest'] as const) for (const p of ['s', 'm', 'l'] as const) for (const d of [false, true]) {
    for (const s of [charSrc(f, p, d), charSrc(f, p, d, 'still', 2), charSrc(f, p, d, 'motion')]) assert.ok(existsSync(new URL(`../public${s}`, import.meta.url)), s)
  }
  const timing = JSON.parse(readFileSync(new URL('../public/character/pen/timing.json', import.meta.url), 'utf8'))
  assert.deepEqual(MOTION_MS, timing.ms)
  // 숨쉬기 반복 장(검토 breathe-v1): 일곱 표정 × l·m × 밝게·어둡게, 되풀이(plays 0), 한 바퀴 길이는 timing.json과 같음
  assert.equal(charSrc('work', 'm', true, 'breathe'), '/character/pen/chajang-work-breathe-front-m-dark@2x.apng')
  assert.equal(charSrc('work', 's', false, 'breathe'), '/character/pen/chajang-work-front-s@1x.png') // s는 숨쉬지 않음
  for (const f of ['base', 'listen', 'work', 'ask', 'done', 'handoff', 'rest'] as const) for (const p of ['m', 'l'] as const) for (const d of [false, true]) {
    const b = charSrc(f, p, d, 'breathe'); assert.ok(existsSync(new URL(`../public${b}`, import.meta.url)), b)
  }
  assert.equal(BREATHE_MS, timing.breathe.ms); assert.equal(timing.breathe.plays, 0); assert.deepEqual(timing.breathe.plates, ['l', 'm'])
  // 옛 3D 렌더 판은 지웠다(1.4.1, 12/13): character/ 바로 아래에는 pen/ 말고 아무것도 없다
  assert.deepEqual(readdirSync(new URL('../public/character/', import.meta.url)), ['pen'])
})

test('표정 고르기: 확인 필요 > 듣는 중 > 끝남 > 일하는 중 > 쉬는 중 > 기본(넘겨받음은 1차에서 건너뜀)', () => {
  assert.equal(pickFace({ ask: 1, typing: true, working: 2 }), 'ask')
  assert.equal(pickFace({ typing: true, doneRecent: true }), 'listen')
  assert.equal(pickFace({ doneRecent: true, working: 1 }), 'done')
  assert.equal(pickFace({ working: 1, rest: true }), 'work')
  assert.equal(pickFace({ rest: true }), 'rest')
  assert.equal(pickFace({}), 'base')
})

test('카드 줄: 비서가 쓴 줄 그대로, 없으면 code 문장(R-312 표와 같음)', () => {
  const c = { ticket: 'R-1', agent: 'codex', title: 't' }
  assert.deepEqual(cardLines({ ...c, state: 'working', code: 'working' }, W), [{ text: 'Codex가 일하는 중' }])
  assert.deepEqual(cardLines({ ...c, state: 'waiting', code: 'waiting', line: { agent: 'claude', text: '' } }, W), [{ text: 'Claude가 답을 기다리는 중' }])
  assert.equal(cardLines({ ...c, state: 'queued', code: 'queued', ahead: 2 }, W)[0].text, '앞의 일 2개')
  assert.equal(cardLines({ ...c, state: 'queued', code: 'queued' }, W)[0].text, '곧')
  assert.deepEqual(cardLines({ ...c, state: 'done', code: 'done', summary: 'RSS 고침.' }, W), [{ text: 'RSS 고침.', done: true }])
  assert.equal(cardLines({ ...c, state: 'failed' }, W)[0].text, '실패')
  assert.equal(cardLines({ ...c, state: 'stopped' }, W)[0].text, '멈춤')
  const own = { ...c, state: 'working', status: { lines: [{ agent: 'codex', text: '읽기 전용으로 검토 중' }] } }
  assert.equal(cardSay(own, W), 'Codex · 읽기 전용으로 검토 중')
  assert.equal(cardStatus({ state: 'waiting' }), 'needs'); assert.equal(cardStatus({ state: 'stopped' }), 'idle')
})

test('단계 막대: 칸 2~4개만, 지금 칸은 범위 안으로', () => {
  assert.equal(steps({ steps: ['쓰기'] }), null)
  assert.deepEqual(steps({ steps: ['쓰기', '검토', '승인'], step: 1 }), { names: ['쓰기', '검토', '승인'], now: 1 })
  assert.deepEqual(steps({ steps: ['a', 'b', 'c', 'd', 'e'], step: 9 }), { names: ['a', 'b', 'c', 'd'], now: 3 })
})

test('오른쪽 위 한 문장과 아래 한 줄', () => {
  const w = { one: '하나만 확인해 주세요', many: (n: number) => `${n}개를 확인해 주세요`, rest: (n: number) => `나머지 ${n}개는 하고 있습니다`, working: (n: number) => `${n}개를 하고 있습니다`, done: (n: number) => `오늘 ${n}개`, none: '없음', sep: ' · ' }
  assert.equal(headLine({ review: 1, working: 4, done: 0 }, w), '하나만 확인해 주세요 · 나머지 4개는 하고 있습니다')
  assert.equal(headLine({ review: 2, working: 0, done: 3 }, w), '2개를 확인해 주세요')
  assert.equal(headLine({ review: 0, working: 2, done: 3 }, w), '2개를 하고 있습니다')
  assert.equal(headLine({ review: 0, working: 0, done: 3 }, w), '오늘 3개')
  assert.equal(headLine({ review: 0, working: 0, done: 0 }, w), '없음')
  const r = { more: (n: number) => `그 밖에 ${n}`, queued: (n: number) => `차례를 기다림 ${n}`, done: (n: number) => `오늘 끝난 일 ${n}`, sep: ' · ' }
  assert.equal(restLine({ more: 2, queued: 1, done: 3 }, r), '그 밖에 2 · 차례를 기다림 1 · 오늘 끝난 일 3')
  assert.equal(restLine({ more: 0, queued: 0, done: 0 }, r), '')
})

test('비서 결정 단추(R-594): 주가 왼쪽, 셋을 넘으면 주와 그다음 하나 + 답하기', () => {
  const a = (ids: string[]) => ids.map((id) => ({ id, label: id }))
  assert.deepEqual(decideButtons({ actions: a(['later', 'push']), primary: 'push' }).buttons.map((b) => [b.id, b.index, b.primary]), [['push', 1, true], ['later', 0, false]])
  const four = decideButtons({ actions: a(['x', 'y', 'push', 'z']), primary: 'push' })
  assert.deepEqual([four.buttons.map((b) => b.id), four.more], [['push', 'x'], true])
  const first = decideButtons({ actions: a(['push', 'x', 'y', 'z']), primary: 'push' })
  assert.deepEqual(first.buttons.map((b) => b.id), ['push', 'x'])
  assert.equal(decideButtons({ actions: a(['a', 'b', 'c']), primary: 'b' }).more, false)
})

test('확인할 것 줄 단추: 권한(reqId·화면 짐작 아님) 허용·거절, 결정 동사, 중대 결정 Touch ID, 그 밖 답하기', () => {
  assert.equal(reviewAct({ kind: 'permission', reqId: 'q' }), 'allowDeny')
  assert.equal(reviewAct({ kind: 'permission', reqId: 'q', manual: true }), 'answer')
  assert.equal(reviewAct({ kind: 'permission' }), 'answer')
  assert.equal(reviewAct({ kind: 'decide', decision: {} }), 'decide')
  assert.equal(reviewAct({ kind: 'decide' }), 'answer')
  assert.equal(reviewAct({ kind: 'gate' }), 'touchId')
  for (const k of ['question', 'ask', 'trust', 'hooks']) assert.equal(reviewAct({ kind: k, reqId: 'q' }), 'answer')
})

test('대화 이어 받기: 같은 seq는 한 번, 차례대로, 카드는 새 값', () => {
  const a: EasyChat = { items: [{ seq: 1, role: 'user', text: 'a' }, { seq: 2, role: 'card', ticket: 'R-1' }], cards: { 'R-1': { ticket: 'R-1', agent: 'claude', title: 't', state: 'working' } }, seq: 2, assistant: null }
  const b: EasyChat = { items: [{ seq: 3, role: 'assistant', text: 'b' }, { seq: 2, role: 'card', ticket: 'R-1' }], cards: { 'R-1': { ticket: 'R-1', agent: 'claude', title: 't', state: 'done' } }, seq: 3, assistant: null }
  const m = mergeChat(a, b)
  assert.deepEqual(m.items.map((i) => i.seq), [1, 2, 3])
  assert.equal(m.cards['R-1'].state, 'done'); assert.equal(m.seq, 3)
})

test('굵은 글·입력 ↵·모드', () => {
  assert.deepEqual(boldParts('**app**의 노트는 **Claude**가'), [{ text: 'app', strong: true }, { text: '의 노트는 ', strong: false }, { text: 'Claude', strong: true }, { text: '가', strong: false }])
  assert.deepEqual(boldParts('그냥 글 *하나*'), [{ text: '그냥 글 *하나*', strong: false }])
  assert.equal(composeKey({ key: 'Enter' }, 'hi'), 'send'); assert.equal(composeKey({ key: 'Enter' }, ' '), 'none')
  assert.equal(composeKey({ key: 'Enter', shift: true }, 'hi'), 'pass'); assert.equal(composeKey({ key: 'Enter', composing: true }, 'hi'), 'pass'); assert.equal(composeKey({ key: 'Enter', keyCode: 229 }, 'hi'), 'pass')
  assert.equal(showEasy('easy'), true); assert.equal(showEasy('normal'), false) // 12/13: 휴대폰 웹(좁은 폭)도 이지
})

test('연결: App이 넓은 화면 이지 모드에서 이지 화면, 사이드바·설정의 seg, 그림은 장식(aria-hidden)이고 못 읽으면 접음', () => {
  const app = read('App.tsx')
  assert.match(app, /if \(showEasy\(mode\) && !soloSessionId\(\) && !easySettings\) \{/)
  assert.match(app, /\{EASY_ENABLED && !narrow && <ModeSwitch to="easy" onMode=\{switchMode\} /)
  assert.doesNotMatch(read('Settings.tsx'), /modeWide/) // 「모드」 줄은 모든 폭(휴대폰은 이지 「오늘」 설정 단추로 옴)
  const ch = read('Chajang.tsx')
  // 감싸는 span이 aria-hidden, 그림은 alt="", 못 읽으면 접음(fallback 기본 null — ⌥Space만 ticket 아이콘)
  assert.match(ch, /aria-hidden>/); assert.match(ch, /alt=""/); assert.match(ch, /if \(bad === src\) return <>\{fallback\}<\/>/); assert.match(ch, /fallback = null/)
  // 움직임(1.4.1 펜 선, iOS A4와 같음): 처음 보일 때·표정이 바뀔 때 APNG 한 번(마지막 장에서 멈춤), 다크 전환·동작 줄이기·움직임 없는 판은 멈춘 그림
  assert.match(ch, /if \(darkChanged \|\| still \|\| !hasMotion\(plate\) \|\| reducedMotion\(\)\) \{ motionPending\.current = false; setShown\(stillOf\(face, plate, dark\)\); return \}/)
  assert.match(ch, /matchMedia\('\(prefers-reduced-motion: reduce\)'\)/)
  assert.match(ch, /URL\.createObjectURL\(b\)/) // 재생마다 새 주소(같은 표정이 다시 와도 처음부터)
  assert.match(ch, /stillOf\(hasMotion\(plate\) && !reducedMotion\(\) && !still \? 'base' : face, plate, dark\)/) // 처음엔 동작이 출발하는 기본 자세
  assert.match(ch, /MOTION_MS\[face\] \+ 200/); assert.match(ch, /charSrc\(face, plate, dark, 'still', 2\)/) // 안전장치: 끝나면 @2x 멈춘 그림
  assert.match(ch, /onError=\{\(\) => setShown\(stillOf\(face, plate, dark\)\)\}/); assert.match(ch, /onError=\{\(\) => setBad\(src\)\}/)
  const css = read('styles.css')
  assert.ok(!css.includes('chajangOut') && !css.includes('chajang--x'), '옛 교차 흐림 CSS가 남지 않음')
  // ⌥Space 입력 줄: 일반은 ticket 아이콘, 이지는 차장 m 64(12/13 밤 DESIGN 7c93e38). 웹 설정 화면에는 차장을 넣지 않는다
  assert.match(read('Summon.tsx'), /\{easy \? <Chajang face="base" plate="m" size=\{64\} fallback=\{<RpIcon name="ticket" size=\{20\} \/>\} \/> : <RpIcon name="ticket" size=\{20\} \/>\}/)
  assert.doesNotMatch(read('Settings.tsx'), /<Chajang/)
  const easy = read('Easy.tsx')
  assert.match(easy, /searchParams\.get\('ask'\)/) // 메뉴바 앱 이지 「답하기」 → /?ask=<세션>
  assert.match(easy, /rpHotkey/)
})

test('에이전트 바꿈 줄(E4, R-726)과 단축키 다시 읽기(railpunchapp, R-246)', () => {
  const easy = read('Easy.tsx')
  assert.match(easy, /it\.code === 'agent-switch'/)
  assert.match(easy, /addEventListener\('railpunchapp'/)
  const ko = JSON.parse(read('i18n/ko.json')).easy.sys
  assert.equal(ko.switch.replace('{from}', 'Claude').replace('{to}', 'Codex'), 'Claude → Codex로 바꿨습니다')
  for (const w of ['prefs', 'limit', 'missing', 'back']) assert.ok(ko.why[w])
})

test('객실과 엔진룸 선택은 같은 단추 두 개, 왼쪽 메뉴에서는 알림 위', () => {
  const css = read('styles.css')
  const app = read('App.tsx'), easy = read('Easy.tsx')
  assert.match(easy, /aria-pressed=\{mode !== to\}/)
  assert.match(easy, /Armchair : SquareTerminal/)
  assert.match(app, /<ModeSwitch to="easy"[^>]*bar__mode/)
  assert.match(css, /\.bar__mode \{ grid-row: 6; grid-column: 1 \/ -1; \}/)
  assert.match(css, /\.pushbtn, \.bar__remote, \.bar__set \{ grid-row: 7;/)
  assert.equal(easy.match(/<ModeSwitch to="normal"/g)?.length, 2)
  assert.match(easy, /<CabinCompanion [^>]*\/>\s*<textarea/)
  assert.match(easy, /asks && !r.manual \? <CabinQuestion/)
  // 바꾸면 한 줄 알림, 휴대폰 웹이 엔진룸으로 바꾼 때만 「되돌리기」 5초. 처음 묻는 화면 값은 건드리지 않음
  assert.match(app, /const switchMode = useCallback\(\(m: SummonMode\) => \{\n\s+setMode\(m\)\n\s+const msg = tr\(m === 'easy' \? 'easy\.switchedEasy' : 'easy\.switchedNormal'\)\n\s+setToast\(msg\); setToastUndo\(narrow && m === 'normal' \? msg : ''\)/)
  assert.match(app, /actNow \|\| undoNow \? 5000 : 2500/)
  assert.match(app, /onClick=\{\(\) => \{ setMode\('easy'\); setToast\(''\) \}\}>\{tr\('easy\.undoSwitch'\)\}/)
  assert.doesNotMatch(app.slice(app.indexOf('const switchMode'), app.indexOf('const undoEl')), /modeAsked/)
  // 이지 화면에도 알림 자리(객실로 바꾼 직후)
  assert.match(app, /\{toast && <div className=\{undoNow \? 'toast toast--act' : 'toast'\} role="status"><span>\{toast\}<\/span>\{undoEl\}<\/div>\}\n\s+<\/>/)
  // ja는 모든 자리 エンジンルーム(機関室 통일 철회), en 짧은 꼴 없음
  const L = (l: string) => JSON.parse(read(`i18n/${l}.json`))
  assert.ok(!JSON.stringify(L('ja')).includes('機関室'))
  for (const l of ['ko', 'en', 'es', 'fr', 'ja', 'zh-Hans', 'zh-Hant']) assert.equal(L(l).easy.modeStandardShort, undefined)
})

test('머리 문장: 답을 기다리는 카드는 「나머지 N개는 하고 있습니다」에서 뺀다(R-229)', () => {
  const w = { one: '하나만 확인해 주세요', many: (n: number) => `${n}개`, rest: (n: number) => `나머지 ${n}개는 하고 있습니다`, working: (n: number) => `${n}개를 하고 있습니다`, done: (n: number) => `${n}`, none: '-', sep: ' · ' }
  const cards = [{ state: 'waiting' }, { state: 'working' }]
  assert.equal(busyCount(cards), 1)
  assert.equal(headLine({ review: 1, working: busyCount(cards), done: 0 }, w), '하나만 확인해 주세요 · 나머지 1개는 하고 있습니다')
  assert.equal(headLine({ review: 1, working: busyCount([{ state: 'waiting' }]), done: 0 }, w), '하나만 확인해 주세요')
  assert.match(read('Easy.tsx'), /working: busyCount\(working\)/)
  const css = readFileSync(new URL('../src/styles.css', import.meta.url), 'utf8')
  assert.match(css, /\.easy__bubble \{[^}]*background: var\(--paper-2\); border: 0;/)
  assert.match(css, /:root\[data-theme="dark"\] \.easy__bubble \{ background: var\(--paper-3\); \}/)
  assert.match(css, /\.easy__btns \.btn \{ flex: 1; min-height: 36px;/)
  assert.match(css, /\.easy__send \{ width: 32px; min-height: 32px; padding: 0; border-radius: 50%;/)
})

// ── 이지 2차(DESIGN ui16b) ──
import { decideAll, easyUsage, fitCols, isBackKey, nextAfter, sheetAct, sheetable, undoText } from '../src/easyRules.ts'

test('2차 사용량: claude → codex, 5h 반올림, 90% 이상만 굵게, 창 없고 한도만이면 「{name} 한도」, 지난 창·없는 값은 뺌', () => {
  const lim = (n: string) => `${n} 한도`
  assert.deepEqual(easyUsage([{ agent: 'codex', windows: [{ kind: '5h', usedPct: 35.4 }] }, { agent: 'claude', windows: [{ kind: '7d', usedPct: 10 }, { kind: '5h', usedPct: 89.6 }] }], 0, lim),
    [{ name: 'Claude', pct: 90, text: 'Claude 90%', strong: true }, { name: 'Codex', pct: 35, text: 'Codex 35%', strong: false }])
  assert.deepEqual(easyUsage([{ agent: 'codex', windows: [], limitedUntil: 2000 }], 1000, lim), [{ name: 'Codex', pct: null, text: 'Codex 한도', strong: true }])
  assert.deepEqual(easyUsage([{ agent: 'codex', windows: [], limitedUntil: 500 }], 1000, lim), [])
  assert.deepEqual(easyUsage([{ agent: 'claude', windows: [{ kind: '5h', usedPct: 50, resetsAt: 900 }] }], 1000, lim), [])
  const wk = (name: string, pct: number) => `${name} 이번 주 ${pct}%`
  assert.deepEqual(easyUsage([{ agent: 'claude', windows: [{ kind: '7d', usedPct: 34.4 }] }, { agent: 'codex', windows: [{ kind: '5h', usedPct: 91 }] }], 0, lim, wk),
    [{ name: 'Claude', pct: 34, weekly: true, text: 'Claude 이번 주 34%', strong: false }, { name: 'Codex', pct: 91, text: 'Codex 91%', strong: true }]) // 7일만 있으면 「이번 주」, 굵기는 보이는 창 기준
  assert.deepEqual(easyUsage([{ agent: 'claude', windows: [{ kind: '7d', usedPct: 95 }, { kind: '5h', usedPct: 10 }] }], 0, lim, wk), [{ name: 'Claude', pct: 10, text: 'Claude 10%', strong: false }])
  assert.deepEqual(easyUsage([{ agent: 'claude', windows: [{ kind: '7d', usedPct: 95 }] }], 0, lim, wk), [{ name: 'Claude', pct: 95, weekly: true, text: 'Claude 이번 주 95%', strong: true }])
  assert.deepEqual(easyUsage([], 0, lim), [])
  assert.deepEqual(easyUsage(undefined, 0, lim), [])
  assert.deepEqual(easyUsage([{ agent: 'gemini', windows: [{ kind: '5h', usedPct: 1 }] }], 0, lim), [])
})

test('2차 승인 시트: 중대 결정은 넣지 않음, 단추 꼴, 결정 동사는 모두(primary 먼저)', () => {
  assert.equal(sheetable({ kind: 'gate' }), false)
  assert.equal(sheetable({ kind: 'decide' }), true)
  assert.equal(sheetAct({ kind: 'permission', reqId: 'q' }), 'allowDeny')
  assert.equal(sheetAct({ kind: 'permission', reqId: 'q', manual: true }), 'details')
  assert.equal(sheetAct({ kind: 'decide', decision: {} }), 'decide')
  assert.equal(sheetAct({ kind: 'question', reqId: 'q', options: ['a'] }), 'options')
  assert.equal(sheetAct({ kind: 'question', options: ['a'] }), 'details')
  assert.equal(sheetAct({ kind: 'question', reqId: 'q', options: ['a'], manual: true }), 'details')
  assert.equal(sheetAct({ kind: 'question', options: ['a'], manual: true }), 'details')
  assert.equal(sheetAct({ kind: 'ask', askId: 'a1', options: ['a'] }), 'options')
  assert.equal(sheetAct({ kind: 'ask', options: ['a'] }), 'details')
  assert.equal(sheetAct({ kind: 'question' }), 'details')
  assert.equal(sheetAct({ kind: 'trust' }), 'details')
  const acts = [{ id: 'a', label: 'A' }, { id: 'b', label: 'B' }, { id: 'c', label: 'C' }, { id: 'd', label: 'D' }]
  const all = decideAll({ actions: acts, primary: 'c' })
  assert.deepEqual(all.map((x) => [x.id, x.index, x.primary]), [['c', 2, true], ['a', 0, false], ['b', 1, false], ['d', 3, false]])
})

test('2차 되돌리기 값과 다음 차례', () => {
  const w = { yes: '됩니다', no: '안 됩니다', yesWith: (s: string) => `됩니다(${s})` }
  assert.deepEqual(undoText('yes', w), { text: '됩니다', strong: false })
  assert.deepEqual(undoText('no', w), { text: '안 됩니다', strong: true })
  assert.deepEqual(undoText('PR 닫기', w), { text: '됩니다(PR 닫기)', strong: false })
  assert.equal(nextAfter(0, 0), null)
  assert.equal(nextAfter(0, 2), 0)
  assert.equal(nextAfter(2, 2), 1)
})

test('2차 「대화로 돌아가기」 키는 ⌘[만', () => {
  assert.equal(isBackKey({ key: '[', metaKey: true }), true)
  assert.equal(isBackKey({ key: '[', metaKey: true, shiftKey: true }), false)
  assert.equal(isBackKey({ key: '[', ctrlKey: true }), false)
  assert.equal(isBackKey({ key: 'Escape' }), false)
})

test('2차 동사 단추 칸 수: 다 들어가면 n칸, 아니면 줄임(넷 → 2, 셋 → 2), 3+1 없음, 최소 1', () => {
  assert.equal(fitCols(4, 100, 440, 8), 4)
  assert.equal(fitCols(4, 120, 440, 8), 2) // 3칸이 들어가도 3+1이 아니라 2×2
  assert.equal(fitCols(2, 300, 440, 8), 1)
  assert.equal(fitCols(3, 150, 440, 8), 2)
  assert.equal(fitCols(3, 500, 440, 8), 1)
  assert.equal(fitCols(0, 10, 440, 8), 1)
})

// ── 아침 브리핑(E5, ui18d) ──
import { briefBlockedList, briefLine, briefSeen, localDay } from '../src/easyRules.ts'

test('브리핑 결과 줄: text 우선, 없으면 확인할 것 → 끝난 일 → 바꿈, 0인 마디 뺌', () => {
  const w = { review: (n: number) => `확인할 것 ${n}`, done: (n: number) => `끝난 일 ${n}`, switched: (n: number) => `에이전트 바꿈 ${n}`, sep: ' · ' }
  const c = { ticket: 'R-1', title: 't', state: 'done' } as never
  const sw = { at: '', from: 'claude', to: 'codex', why: 'limit' }
  const bl = { kind: 'permission', sessionId: 'R-2' }
  assert.equal(briefLine({ text: ' 밤새 셋 끝남 ', done: [c], switches: [], blocked: [] }, w), '밤새 셋 끝남')
  assert.equal(briefLine({ done: [c, c, c], switches: [sw], blocked: [bl] }, w), '확인할 것 1 · 끝난 일 3 · 에이전트 바꿈 1')
  assert.equal(briefLine({ done: [c], switches: [], blocked: [] }, w), '끝난 일 1')
  assert.equal(briefLine({ done: [], switches: [sw, sw], blocked: [] }, w), '에이전트 바꿈 2')
  assert.equal(briefLine({ text: '', done: [], switches: [], blocked: [bl] }, w), '확인할 것 1')
})

test('브리핑 목록: 오늘 확인할 것과 같은 줄은 뺌(셈은 전체)', () => {
  const blocked = [{ kind: 'permission', sessionId: 'A', reqId: 'q1' }, { kind: 'question', sessionId: 'B', reqId: 'q2' }]
  assert.deepEqual(briefBlockedList(blocked, [{ kind: 'permission', sessionId: 'A', reqId: 'q1' }]).map((x) => x.sessionId), ['B'])
  assert.equal(briefBlockedList(blocked, []).length, 2)
})

test('브리핑 seen: 시각 전에는 안 보냄, 시각 뒤 처음이면 마지막 본 시각을 그날 값으로 붙들고, 그날 내내 같은 값', () => {
  const t = (h: number, m = 0) => new Date(2026, 11, 13, h, m).getTime()
  const day = localDay(t(8))
  assert.deepEqual(briefSeen(t(7, 0), '07:30', null, t(6)), { store: null })
  assert.deepEqual(briefSeen(t(8), null, null, t(6)), { store: null })
  const first = briefSeen(t(8), '07:30', null, t(6))
  assert.deepEqual(first, { seen: t(6), store: { date: day, seen: t(6) } })
  // 같은 날 다시(그 사이 본 시각이 바뀌어도) 붙든 값
  assert.deepEqual(briefSeen(t(9), '07:30', first.store, t(8, 30)), { seen: t(6), store: first.store })
  // 어제 붙든 값은 쓰지 않음
  const old = { date: '2026-12-12', seen: 1 }
  assert.deepEqual(briefSeen(t(8), '07:30', old, t(6)).store, { date: day, seen: t(6) })
  // 처음 쓰는 기기(본 적 없음)는 보내지 않음(서버가 어제 브리핑 시각부터)
  assert.deepEqual(briefSeen(t(8), '07:30', null, null), { seen: undefined, store: { date: day, seen: 0 } })
  assert.deepEqual(briefSeen(t(9), '07:30', { date: day, seen: 0 }, t(8)), { seen: undefined, store: { date: day, seen: 0 } })
})

test('휴대폰 웹 이지(12/13): 인사·줄 수·줄 단추·처음 묻기', () => {
  assert.equal(greetingOf(4), 'evening'); assert.equal(greetingOf(5), 'morning'); assert.equal(greetingOf(10), 'morning')
  assert.equal(greetingOf(11), 'afternoon'); assert.equal(greetingOf(17), 'afternoon'); assert.equal(greetingOf(18), 'evening'); assert.equal(greetingOf(23), 'evening')
  assert.deepEqual(PHONE_SHOWN, { review: 3, working: 3, done: 5 })
  // 권한은 허용·거절, 손으로 답할 권한·중대 결정·폴더 믿기는 세션(패스키·PIN 관문 그대로), 질문·비서 결정은 시트
  assert.equal(phoneAct({ kind: 'permission', reqId: 'q1' }), 'allowDeny')
  assert.equal(phoneAct({ kind: 'permission', reqId: 'q1', manual: true }), 'session')
  assert.equal(phoneAct({ kind: 'gate' }), 'session')
  assert.equal(phoneAct({ kind: 'trust' }), 'session')
  assert.equal(phoneAct({ kind: 'decide', decision: { actions: [] } }), 'sheet')
  assert.equal(phoneAct({ kind: 'decide' }), 'session')
  assert.equal(phoneAct({ kind: 'ask', askId: 'a1', options: ['네', '아니요'] }), 'sheet')
  assert.equal(phoneAct({ kind: 'question', reqId: 'q2', options: ['A'] }), 'sheet')
  assert.equal(phoneAct({ kind: 'question' }), 'session')
  // 처음 묻기: 휴대폰 웹에서 짝 맺기를 막 끝냈고, 아직 안 묻고, 모드를 고른 적 없을 때만
  assert.equal(wantModeAsk({ phone: true, justPaired: true, asked: false, mode: null }, true), true)
  assert.equal(wantModeAsk({ phone: true, justPaired: true, asked: false, mode: null }, false), false) // 이지 스위치가 꺼진 판(1.4.0)은 묻지 않는다
  assert.equal(wantModeAsk({ phone: true, justPaired: true, asked: false, mode: null }), true) // 1.4.1 줄 빌드 값은 켬(features.ts)
  assert.equal(wantModeAsk({ phone: true, justPaired: false, asked: false, mode: null }, true), false) // 이미 짝이 있던 사람(업데이트)
  assert.equal(wantModeAsk({ phone: true, justPaired: true, asked: true, mode: null }, true), false)
  assert.equal(wantModeAsk({ phone: true, justPaired: true, asked: false, mode: 'normal' }, true), false)
  assert.equal(wantModeAsk({ phone: false, justPaired: true, asked: false, mode: null }, true), false)
})

test('휴대폰 웹 이지 연결: App이 좁은 폭에 phone, 관문 시트, 처음 묻기, 설정 단추', () => {
  const app = read('App.tsx')
  assert.match(app, /phone=\{narrow\} onSettings=\{\(\) => setEasySheet\(true\)\}/) // 객실 머리 톱니 = 「객실 설정」 한 장(1.4.1, Mac·휴대폰 모두)
  // 이지 화면에서도 휴대폰 입력 관문(패스키·PIN) 시트가 뜬다
  const easyBranch = app.slice(app.indexOf('if (showEasy(mode)'), app.indexOf('// ── 세션 메뉴(W65)'))
  assert.match(easyBranch, /liveToken === RTC && <GateAskHost/)
  assert.match(app, /if \(EASY_ENABLED && \(\(askMode && liveToken\) \|\| \(!liveToken && location\.hash\.includes\('modeask=1'\)\)\)\) return <ModeAsk onPick=\{answerModeAsk\} \/>/)
  const easy = read('Easy.tsx')
  assert.match(easy, /useBackLayer\(!!sheet, closeSheet\)/)
  // 처음 묻기 흐름: 짝 맺기 뒤에는 늘 새 페이지(reload·location.replace)라 표시를 저장소로 넘긴다 — 짝을 맺는 두 길 모두 저장 바로 뒤에 표시, App은 첫 RTC 연결에서 읽고 지움
  const rl = read('rtcLink.ts'), rtc = read('rtc.ts')
  assert.match(rl, /await savePaired\(paired\)\n  markJustPaired\(\)/) // 6자리 번호
  assert.match(rtc, /out\.perMac !== false\) \}\)\n  markJustPaired\(\)/) // QR(pairFromHash)
  assert.equal((rl + rtc).match(/await savePaired\(/g)?.length, 2) // 짝을 저장하는 곳이 늘면 여기서 걸린다
  assert.match(app, /const justPaired = read\(JUST_PAIRED\) === '1'/)
  // 지우기는 그리는 중이 아니라 효과에서(StrictMode dev 두 번 그리기에도 둘 다 같은 값을 읽음, 검토)
  assert.match(app, /useEffect\(\(\) => \{ if \(live\?\.ok && live\.token === RTC\) \{ try \{ localStorage\.removeItem\(JUST_PAIRED\) \}/)
  const askBlock = app.slice(app.indexOf('if (live !== seenLive)'), app.indexOf('const answerModeAsk'))
  assert.equal(askBlock.split('useEffect')[0].includes('removeItem'), false)
  assert.doesNotMatch(app, /sawPair/) // 페이지 안 state로는 새로 고침을 넘지 못한다
  assert.ok(easy.includes('aria-controls={`easy-pane-${tab === x.key ? current : x.key}`}'))
  assert.ok(easy.includes('aria-labelledby={`easy-tabname-${tab}`}'))
  assert.equal(easy.match(/role="tabpanel"/g)?.length, 5) // 오늘·대화·진행·날짜별 목록과 기록·비활성 탭
  // 패널 이름은 탭 글자만(배지 「확인할 것 N」을 패널 이름에 넣지 않음, 검토)
  for (const k of ['today', 'chat']) assert.match(easy, new RegExp(`id="easy-pane-${k}" tabIndex={-1} role="tabpanel" aria-labelledby="easy-tabname-${k}"`))
  assert.match(easy, /<span className="easy__tabName" id=\{`easy-tabname-\$\{x\.key\}`\}>/); assert.match(easy, /useBackLayer\(!!peek, back\)/)
  assert.match(easy, /if \(phone\) setTab\('chat'\)/) // 오늘·진행에서 보내면 대화로
  assert.match(easy, /placeholder=\{offPhone \? tr\('easy\.offlineHint'\) : handOff\}/)
  const css = read('styles.css')
  assert.match(css, /\.easy--phone \.easy__input \{[^}]*font-size: 16px/) // iOS 확대 막기
  assert.match(css, /:root\.kb-open \.easy__tabs \{ display: none; \}/)
  const ask = read('ModeAsk.tsx')
  assert.match(ask, /useState<SummonMode \| null>\(null\)/) // 미리 골라 두지 않음
  assert.match(ask, /onPick\('normal'\)/) // 나중에 정하기 = 일반
})

test('묶음 결정 규칙(DESIGN ui21, 서버 7c767ac): 2개 이상만 묶음 · 메타 · 답 몸통 · 적용 줄 · 결과', async () => {
  const { batchItems, batchMeta, batchManyProjects, batchBody, applyLine, batchOutcome } = await import('../src/easyRules.ts')
  // 옛 서버(items 없음)·1개는 지금 결정 그대로
  assert.equal(batchItems(undefined), null); assert.equal(batchItems({}), null); assert.equal(batchItems({ items: [{ ticket: 'R-1' }] }), null)
  const items = [{ ticket: 'R-1' }, { ticket: 'R-2' }, { ticket: 'R-3' }]
  assert.equal(batchItems({ items })?.length, 3)
  const word = (n: number) => `일 ${n}개`
  assert.equal(batchMeta(items, () => 'app', word), '일 3개 · app')
  assert.equal(batchMeta(items, (t) => (t === 'R-3' ? 'blog' : 'app'), word), '일 3개')
  assert.equal(batchMeta(items, () => undefined, word), '일 3개') // 프로젝트를 모르면 개수만
  assert.equal(batchManyProjects(items, () => 'app'), false); assert.equal(batchManyProjects(items, (t) => (t === 'R-3' ? 'blog' : 'app')), true)
  // 다 골랐으면 items를 빼고(서버: 빼면 전부), 뺐으면 고른 것만 항목 차례로, 하나도 없으면 보내지 않음
  assert.deepEqual(batchBody(items, new Set(['R-3', 'R-1', 'R-2'])), {})
  assert.deepEqual(batchBody(items, new Set(['R-3', 'R-1'])), { items: ['R-1', 'R-3'] })
  assert.equal(batchBody(items, new Set()), null)
  assert.equal(batchBody(items, new Set(['R-9'])), null) // 질문에 없는 티켓은 보내지 않는다
  assert.deepEqual(applyLine(3, 3), { key: 'easy.batch.applyAll', vars: { n: 3 } })
  assert.deepEqual(applyLine(3, 2), { key: 'easy.batch.applyN', vars: { m: 2 } })
  assert.deepEqual(applyLine(3, 0), { key: 'easy.batch.pickOne', vars: {} })
  assert.deepEqual(batchOutcome([{ ticket: 'R-1', result: 'chosen' }, { ticket: 'R-2', result: 'skipped' }]), { stay: false, chosen: 1 })
  assert.deepEqual(batchOutcome([{ ticket: 'R-1', result: 'blocked', why: 'gate' }, { ticket: 'R-2', result: 'chosen' }]), { stay: true, chosen: 1 })
  assert.deepEqual(batchOutcome([{ ticket: 'R-1', result: 'blocked', why: 'gone' }]), { stay: true, chosen: 0 })
  assert.deepEqual(batchOutcome(undefined), { stay: false, chosen: 0 }) // 옛 서버 응답(items 없음)은 다음 것으로
})

test('묶음 결정 화면 연결: 줄은 「답하기」 하나 · 시트 체크 목록 · bad-items · 결과 · ⌥Space·브리핑 메타', () => {
  const easy = read('Easy.tsx'), sheet = read('EasySheet.tsx'), summon = read('Summon.tsx'), brief = read('EasyBrief.tsx'), css = read('styles.css')
  // 확인할 것 줄: 묶음이면 동사 단추 대신 「답하기」 → 시트, 메타는 「일 {n}개」
  assert.match(easy, /else if \(batch\) btns = <button type="button" className="btn btn--sm" onClick=\{\(\) => onSheet\(r\)\}>\{tr\('summon\.answer'\)\}<\/button>/)
  assert.match(easy, /batch \? batchMeta\(batch, /)
  // 답: 고른 티켓을 items로, 서버 응답 items를 돌려줌
  assert.match(easy, /api\.askAnswer\(liveToken, r\.sessionId, r\.askId, \{ choice: index, \.\.\.body \}\); loadChat\(\); return out\.items/)
  // 시트: 체크 칸은 role=checkbox(Space·↵), 처음엔 모두 고름, 0개면 동작 단추 꺼짐·보내지 않음, 되돌리기는 띠에서 빠짐, 아래 「원문과 바뀐 파일」 없음
  assert.match(sheet, /role="checkbox" aria-checked=\{on\}/)
  assert.match(sheet, /new Set\(items\.map\(\(x\) => x\.ticket\)\)\) : new Set<string>\(\) \/\/ 처음에는 모두 고름/)
  assert.match(sheet, /disabled=\{busy \|\| m === 0\}/)
  assert.match(sheet, /if \(!body\) return \/\/ 빈 목록은 보내지 않는다/)
  assert.match(sheet, /const undo = !items && facts\?\.undo/)
  assert.match(sheet, /\{!items && \(files > 0 \|\| act !== 'details'\)/)
  // 400 bad-items: 시트를 두고 「질문이 바뀌었습니다」 + 목록 새로(세션 화면으로 가지 않음, iOS 검토와 같음)
  assert.ok(sheet.indexOf("e.reason === 'bad-items') { setChanged(true); onStale?.(); return }") < sheet.indexOf('(e.status === 400 || e.status === 409)) { setBusy(false); details(r)'))
  assert.match(sheet, /tr\('ask\.changed'\)/)
  // 막힌 항목이 있으면 넘기지 않고 결과(「확인」), 없으면 다음 것
  assert.match(sheet, /if \(!batchOutcome\(res\)\.stay\) return false; setDone/)
  assert.match(sheet, /tr\('easy\.batch\.ok'\)/)
  assert.match(sheet, /res\?\.why === 'gone' \? tr\('easy\.batch\.whyGone'\) : tr\('easy\.batch\.whyGate'\)/)
  // Eye: 그 일 자세히 보기, 고름은 부르는 쪽(Easy)이 붙들어 돌아오면 그대로
  assert.match(easy, /picks=\{batchPicks\}/)
  // ⌥Space·브리핑: 「일 {n}개」, ⌘↵는 지금 decide 규칙 그대로(rowAct answer)
  assert.match(summon, /const meta = batch \? batchMeta\(batch, projectOf, /)
  assert.match(summon, /\{r\.meta && <span className="summon__meta">\{r\.meta\}<\/span>\}\{r\.text\}/)
  assert.match(brief, /tr\('easy\.batch\.tasksN', \{ n: r\.decision!\.items!\.length \}\)/)
  // 스타일: 체크 칸 18·모서리 4, 단추 줄은 시트 바닥에 붙음, 휴대폰 줄 56·Eye 44
  assert.match(css, /\.easy__bcheck \{[^}]*width: 18px; height: 18px;[^}]*border: 1\.5px solid var\(--ink-2\); border-radius: 4px;/)
  assert.match(css, /\.easy__bfoot \{ position: sticky; bottom: 0;/)
  assert.match(css, /\.easy__bfoot \{[^}]*border-top: 1px solid var\(--steel-2\);/) // 바닥 단추 줄 위 선(iOS와 같음, DESIGN ui24)
  assert.match(css, /\.easy__bitem:last-child \{ border-bottom: 0; \}/)
  assert.doesNotMatch(css, /var\(--focus/) // 없는 토큰: 초점 고리는 accent 2px(검토 대조)
  assert.match(css, /\.easy__bmain:focus-visible \{ outline: 2px solid var\(--accent\);/)
  assert.match(css, /\.easy__bmain \{ min-height: 56px; \}/)
})

test('묶음 결정 문구 7개 언어(DESIGN ui21 표)', () => {
  const ko = JSON.parse(read('i18n/ko.json')).easy.batch, en = JSON.parse(read('i18n/en.json')).easy.batch, fr = JSON.parse(read('i18n/fr.json')).easy.batch
  assert.equal(ko.tasksN, '일 {n}개'); assert.equal(ko.answered, '「{label}」 · {m}개에 답했습니다'); assert.equal(ko.ok, '확인')
  assert.equal(en.pickedOf, '{m} of {n} selected'); assert.deepEqual(en.filesN, { one: '{n} file changed', other: '{n} files changed' }) // stopped.line 조각과 같음(iOS 검토), en·es·fr는 단수 꼴
  assert.deepEqual(fr.filesN, { one: '{n} fichier modifié', other: '{n} fichiers modifiés' }); assert.equal(ko.filesN, '바뀐 파일 {n}개')
  assert.equal(fr.answered, '« {label} » · réponse pour {m}')
  for (const l of ['ja', 'zh-Hans', 'zh-Hant', 'es']) assert.equal(Object.keys(JSON.parse(read(`i18n/${l}.json`)).easy.batch).length, 15)
})

test('시트 → 자세히 보기 → 돌아오기: 연 때의 rows가 아니라 지금 queue, 결과 화면에서 갔으면 그 묶음을 빼고 다음 줄(R-959)', async () => {
  const sheet = read('EasySheet.tsx'), easy = read('Easy.tsx')
  const { nextAfter } = await import('../src/easyRules.ts')
  assert.match(sheet, /if \(!done\) return \[queue, at\]\n    const rest = queue\.filter\(\(_, i\) => i !== at\)\n    return \[rest, nextAfter\(at, rest\.length\) \?\? 0\]/)
  assert.doesNotMatch(sheet, /onDetails\(r, at\)/) // 모든 자세히 보기 길이 backTo를 거친다
  assert.match(sheet, /onItem=\{\(x, title\) => \{ const \[rows, i\] = backTo\(\); onItem\?\.\(x, title, i, rows\) \}\}/)
  assert.doesNotMatch(easy, /sheetRows: sheet\.rows/) // 옛 목록으로 다시 열지 않는다
  assert.match(easy, /onItem=\{\(x, title, at, rows\) => open\(x\.ticket, title, 'sheet', \{ sheetAt: at, sheetRows: rows \}\)\}/)
  assert.match(easy, /p\?\.from === 'sheet' && p\.sheetRows\?\.length\) setSheet/) // 남은 줄이 없으면 시트를 열지 않는다
  // 결과 화면에서 [권한, 묶음] 중 묶음(1)으로 갔으면 남은 [권한]의 0으로, 묶음 하나뿐이면 남는 것 없음(시트 안 엶)
  assert.equal(nextAfter(1, 1), 0); assert.equal(nextAfter(0, 0), null)
})
test('이지 스위치(1.4.0은 끔, 1.4.1에서 features.ts 한 줄로 켬)', () => {
  const feat = readFileSync(new URL('../src/features.ts', import.meta.url), 'utf8')
  assert.match(feat, /^export const EASY_ENABLED = true$/m)
  const app = readFileSync(new URL('../src/App.tsx', import.meta.url), 'utf8')
  const set = readFileSync(new URL('../src/Settings.tsx', import.meta.url), 'utf8')
  assert.match(app, /if \(EASY_ENABLED && \(\(askMode && liveToken\) \|\| /) // 처음 묻기(#modeask=1 예시 포함)
  assert.match(app, /\{EASY_ENABLED && !narrow && <ModeSwitch /) // 사이드바 모드 변경 아이콘
  assert.match(set, /\{EASY_ENABLED && \(\n\s+<div className="set__row">\n\s+<div className="set__label">\n\s+<strong>\{tr\('easy\.modeLabel'\)\}/) // 설정 「모드」 줄
  assert.match(set, /\{EASY_ENABLED && liveToken && <BriefSetting /) // 아침 브리핑 설정
  assert.match(readFileSync(new URL('../src/Summon.tsx', import.meta.url), 'utf8'), /\{EASY_ENABLED && <button type="button" className="summon__key summon__mode"/) // ⌥Space 바닥 줄 ⌘E 안내(모드 이름은 seg로, DESIGN-sm2b)
  assert.match(readFileSync(new URL('../src/Summon.tsx', import.meta.url), 'utf8'), /\{EASY_ENABLED && \(\n\s+<span className="seg seg--sm summon__seg" role="radiogroup" aria-label=\{tr\('summon\.modeName'\)\}>/) // 창 안 seg, 꺼진 판엔 없음
  // 모드는 모두 modeOf를 거친다(이지 화면·⌥Space 창 mode). 바로 rp.mode를 'easy'와 견주는 곳이 없어야 저장 값이 새지 않는다
  for (const f of ['App.tsx', 'Settings.tsx', 'Summon.tsx', 'Easy.tsx']) {
    const src = readFileSync(new URL(`../src/${f}`, import.meta.url), 'utf8')
    assert.doesNotMatch(src, /getItem\('rp\.mode'\)\s*===/, f)
  }
})
test('차장 줄이기(DESIGN ui29): 말을 거는 자리에만, 한 화면에 하나', () => {
  const easy = read('Easy.tsx')
  // 남는 자리: 빈 화면 120(대화·오늘 / 진행), 「오늘」 머리 인사 64, 오른쪽 아래 120, 쓰는 중 말풍선 64(① 좁은 폭 이름표 · 보통), 끝남 단추 옆 64, 맨 아래 비서 말 64(좁은 폭 이름표 64 · 보통 64), 새 대화 첫 인사 120(⑥, 아침 브리핑 64는 EasyBrief.tsx)
  assert.deepEqual(easy.match(/<Chajang [^>]*>/g)?.map((x) => x.match(/size=\{(\d+)\}/)?.[1]), ['120', '64', '120', '120', '64', '64', '64', '64', '64', '120'])
  assert.match(read('EasyBrief.tsx'), /<Chajang [^>]*plate="m" size=\{64\}/)
  // 뺀 자리: 이지 화면 머리 24·오른쪽 위 64·「진행」 머리 28·진행 카드 40·「대화로 돌아가기」 24·승인 시트 40·⌥Space 36
  assert.doesNotMatch(read('EasySheet.tsx'), /Chajang/)
  assert.equal(read('Summon.tsx').match(/<Chajang /g)?.length, 1) // ⌥Space는 이지 입력 줄 하나만(12/13 밤)
  // 맨 아래 비서 말에만: 지난 말은 같은 72 빈 자리. Mac 넓은 화면에 브리핑이 함께 보이면 대화(빈 화면 포함)의 차장을 그리지 않는다(chatSpot 'none')
  assert.match(easy, /const sideBrief = !phone && wide && !!brief/)
  assert.match(easy, /const spot = chatSpot\(\{ briefShown: sideBrief \|\| sideShown, settled: endShown, lastSay, empty, fresh \}\)/)
  assert.match(easy, /face=\{\(spot === 'say' && !typingFace && it\.seq === lastSay\) \|\| \(spot === 'fresh' && isNewChat\(it\)\)\}/)
  assert.match(easy, /\{face \? <Chajang face="base" plate="m" size=\{64\} className="easy__sayFace" fallback=\{blank\} still=\{still\} breathe=\{x\.breathe\} \/> : blank\}/)
  // 그림을 못 읽는 판이면 빈 자리도 접는다(지난 말까지 모두 같이 접혀 줄은 그대로 맞음)
  assert.match(easy, /const charOk = useCharOk\('base', 'm'\)/)
  // 좁은 폭(360 미만): 이름표(차장 64 + 「{name}」), 지난 말 72칸 비움 없음(DESIGN-live2)
  assert.match(easy, /const blank = charOk && !noFace && !x\.narrow \? <span className="easy__sayFace" aria-hidden \/> : null/)
  assert.match(easy, /<div className="easy__tag"><Chajang face="base" plate="m" size=\{64\}[^>]*\/><span className="easy__tagName">\{tr\('easy\.name'\)\}<\/span><\/div>/)
  assert.match(easy, /const narrow = !useWide\(360\)/)
  assert.match(read('Chajang.tsx'), /img\.onerror = \(\) => \{ known\.set\(src, false\)/)
  assert.match(easy, /\{face && <Chajang face=\{text\.trim\(\) \? 'listen' : 'base'\} plate="l" size=\{120\} \/>\}/)
  assert.match(easy, /const emptyBlock = emptyOf\(spot === 'empty'\)/)
  // 「오늘」 머리 인사 64는 브리핑이 없고 빈 화면이 아닐 때만(머리 중 유일한 예외)
  assert.match(easy, /\{!brief && !todayEmpty && <Chajang face="base" plate="m" size=\{64\} className="easy__greetFace" breathe=\{allBusy\} \/>\}/)
  // 뺀 자리의 CSS도 남기지 않는다
  const css = read('styles.css')
  for (const sel of ['.easy__cardHead .chajang', '.easy__back .chajang', '.easy__todayHead .chajang', '.easy__paneHead .chajang', '.easy__me .chajang', '.easy__sheetHead .chajang', '.summon__lead--face']) assert.ok(!css.includes(sel), sel)
})
test('켜도 지금 쓰는 사람은 일반 화면(사용자 12/13 「지금 켜자」): 처음 묻기는 휴대폰 웹 새 짝만', () => {
  // 기본은 일반: 저장 값이 없거나 normal이면 normal, 휴대폰 웹 폭이면 저장 값이 easy여도 normal
  assert.equal(modeOf(null, false, true), 'normal')
  assert.equal(modeOf('normal', false, true), 'normal')
  assert.equal(modeOf('easy', true, true), 'normal')
  assert.equal(modeOf('easy', false, true), 'easy') // 사람이 고른 경우만
  const base = { phone: true, justPaired: true, asked: false, mode: null }
  assert.equal(wantModeAsk(base, true), true) // 휴대폰 웹에서 새로 짝을 맺은 첫 연결
  assert.equal(wantModeAsk({ ...base, phone: false }, true), false) // Mac 화면(지금 쓰는 사람)은 묻지 않음
  assert.equal(wantModeAsk({ ...base, justPaired: false }, true), false) // 이미 짝 맺은 휴대폰 웹
  assert.equal(wantModeAsk({ ...base, asked: true }, true), false)
  assert.equal(wantModeAsk({ ...base, mode: 'normal' }, true), false)
})
test('비서 폴더 첫 신뢰(12/13 첫 이지 실기): 답하기가 비서 세션 터미널을 열고, 이름은 언어별 차장', () => {
  // 확인 줄: 비서 자신이면 「Porter · default」 대신 비서 이름 하나, 맡긴 세션은 그대로
  const row = { kind: 'trust', ticket: 'PA-01', sessionId: 'PA-01', project: 'default', title: 'Porter', assistant: true }
  assert.deepEqual(nameAssistant(row, '차장'), { ...row, title: '차장', project: undefined })
  const child = { ...row, assistant: false, title: '블로그 고치기', project: 'blog' }
  assert.equal(nameAssistant(child, '차장'), child)
  assert.equal(phoneAct({ kind: 'trust' }), 'session') // 신뢰 화면은 대신 답하지 않고 세션(터미널)으로
  // 세션 창·이지 자세히 보기는 SoloFind(보통 목록에 없으면 ?assistant=1로 kind assistant만 찾음)
  const app = read('App.tsx')
  assert.equal((app.match(/<SoloFind id=/g) ?? []).length, 2)
  assert.doesNotMatch(app, /<SoloSession /)
  const solo = readFileSync(new URL('../src/SoloSession.tsx', import.meta.url), 'utf8')
  assert.match(solo, /api\.sessionsAll\(tk\)\)\.find\(\(x\) => x\.id === id && x\.kind === 'assistant'\)/)
  assert.match(solo, /ready=\{!!liveToken && \(!!found \|\| extra\.looked\)\}/) // 찾아보기 전에는 「없어짐」을 내지 않는다
  assert.match(readFileSync(new URL('../src/live.ts', import.meta.url), 'utf8'), /sessionsAll: \(tk: string\) => call<LiveSession\[\]>\(tk, '\/api\/sessions\?assistant=1'\)/)
  assert.match(read('Easy.tsx'), /\.map\(\(r\) => nameAssistant\(r, tr\('easy\.name'\)\)\)/)
})

import { askBeforeNew, chatSpot, freshChat, fromChatStart, isNewChat, showSettled } from '../src/easyRules.ts'
test('새 대화(1.4.1): new-chat 경계부터만 보이고, 내 말이 있을 때만 묻는다', () => {
  const it = (seq: number, role: string, code?: string) => ({ seq, role, code })
  const old = [it(1, 'user'), it(2, 'assistant')]
  assert.deepEqual(fromChatStart(old), old)
  assert.deepEqual(fromChatStart([...old, it(3, 'system', 'new-chat'), it(4, 'user')]).map((x) => x.seq), [3, 4])
  assert.deepEqual(fromChatStart([it(1, 'system', 'new-chat'), it(2, 'user'), it(3, 'system', 'new-chat')]).map((x) => x.seq), [3])
  // after로 이어 받다 경계 줄을 받으면 목록을 비운다
  const prev: EasyChat = { items: old, cards: {}, seq: 2, assistant: null }
  assert.deepEqual(mergeChat(prev, { items: [it(3, 'system', 'new-chat')], cards: {}, seq: 3, assistant: null }).items.map((x) => x.seq), [3])
  assert.deepEqual(mergeChat(null, { items: [...old, it(3, 'system', 'new-chat')], cards: {}, seq: 3, assistant: null }).items.map((x) => x.seq), [3])
  assert.ok(isNewChat({ role: 'system', code: 'new-chat' }) && !isNewChat({ role: 'system', code: 'restarted' }))
  assert.equal(askBeforeNew([it(1, 'system', 'new-chat'), it(2, 'assistant')]), false)
  assert.equal(askBeforeNew(old), true)
  assert.equal(freshChat([it(1, 'system', 'new-chat')]), true)
  assert.equal(freshChat([it(1, 'system', 'new-chat'), it(2, 'user')]), true) // 차장이 답하기 전까지 첫 인사에 차장
  assert.equal(freshChat([it(1, 'system', 'new-chat'), it(2, 'user'), it(3, 'assistant')]), false)
  assert.equal(freshChat(old), false)
})
test('끝남 두 단추(1.4.1): settled가 맨 아래 차장 말일 때만, 같은 seq엔 한 번, 치면 사라짐', () => {
  assert.equal(showSettled(5, 5, 0, false), true)
  assert.equal(showSettled(0, 5, 0, false), false)
  assert.equal(showSettled(undefined, 5, 0, false), false)
  assert.equal(showSettled(5, 7, 0, false), false) // 새 비서 말이 왔음
  assert.equal(showSettled(5, 5, 5, false), false) // 이미 넘김
  assert.equal(showSettled(5, 5, 0, true), false) // 치는 중
  const easy = read('Easy.tsx')
  assert.match(easy, /const endShown = showSettled\(settledSeq, lastSay, dismissed, !!text\.trim\(\)\) && review\.length === 0/)
  assert.match(easy, /if \(endShown && e\.target\.value\.trim\(\)\) dismiss\(settledSeq\)/)
  // 화면 읽기 숨은 글이 두 층(칩·두 단추) 앞, 「새로운 질문하기」는 묻지 않고 새 대화
  assert.match(easy, /<span className="sr">\{tr\('easy\.end\.sr'\)\}<\/span>\s*\{top && \(/)
  assert.match(easy, /<div className="easy__endBtns">\s*<button[^>]*onClick=\{onMore\}/)
  assert.match(easy, /onFresh=\{\(\) => \{ dismiss\(settledSeq\); void startNew\(null\) \}\}/)
  assert.match(read('styles.css'), /\.easy__endBtn\.btn \{ min-height: 32px; height: auto; padding: 0 12px; border-radius: 8px; font: 600 13px var\(--font\);/)
})
test('차장 자리(1.4.1): 한 화면 하나, 브리핑 > 끝남 단추 옆 > 맨 아래 말 > 빈 화면 > 첫 인사', () => {
  const base = { briefShown: false, settled: false, lastSay: -1, empty: false, fresh: false }
  assert.equal(chatSpot({ ...base, briefShown: true, settled: true, lastSay: 3 }), 'none')
  assert.equal(chatSpot({ ...base, settled: true, lastSay: 3 }), 'end')
  assert.equal(chatSpot({ ...base, lastSay: 3, fresh: true }), 'say')
  assert.equal(chatSpot({ ...base, empty: true }), 'empty')
  assert.equal(chatSpot({ ...base, fresh: true }), 'fresh')
  assert.equal(chatSpot(base), 'none')
  // 새 말로 옮겨 갈 때는 다시 움직이지 않음
  assert.match(read('Easy.tsx'), /still=\{it\.seq !== firstSay\.current\}/)
  assert.match(read('Chajang.tsx'), /if \(darkChanged \|\| still \|\| !hasMotion\(plate\) \|\| reducedMotion\(\)\)/)
})
test('새 대화 단추·확인·409 자리, 보관된 카드는 보관함 항목으로(1.4.1)', () => {
  const easy = read('Easy.tsx')
  assert.match(easy, /call<\{ ok: boolean; seq: number; running\?: number \}>\(liveToken, from \? `\/api\/easy\/chats\/\$\{encodeURIComponent\(from\.id\)\}\/resume` : '\/api\/easy\/new', \{ method: 'POST'/)
  assert.match(easy, /if \(e instanceof ApiError && e\.status === 409 && e\.reason === 'decide-pending'\) \{ setResumeFrom\(from\); setNewAsk\('blocked'\); return \}/)
  assert.match(easy, /tr\(resume \? 'easy\.newBlocked\.resumeBody' : 'easy\.newBlocked\.body', \{ name: tr\('easy\.name'\) \}\)/)
  assert.match(easy, /className="btn btn--ghost btn--icon easy__newIcon" onClick=\{askNew\}[^>]*aria-label=\{tr\('easy\.newChat'\)\}[^>]*><SquarePen size=\{20\}/)
  assert.match(easy, /className="btn btn--ghost btn--sm easy__new" onClick=\{askNew\}[^>]*><SquarePen size=\{14\} aria-hidden \/>\{tr\('easy\.newChat'\)\}<\/button>/)
  assert.match(easy, /role="alertdialog" aria-modal="true" aria-labelledby="easy-new-q" aria-describedby="easy-new-d"/)
  // 모르는 시스템 줄에 글이 없으면 빈 줄을 그리지 않는다
  assert.match(easy, /const t = sysLine\(it\); return t \? <p className="easy__sys">\{t\}<\/p> : null/)
  assert.match(easy, /setPeek\(\{ id, title, from, shelf: !many && !!cardOf\(id\)\?\.shelved, list: many, \.\.\.extra \}\)/)
  assert.match(easy, /peek\.shelf && renderShelf \? renderShelf\(peek\.id,/)
  const shelf = read('EasyShelf.tsx')
  assert.match(shelf, /api\.shelf\(liveToken\)/)
  assert.match(shelf, /api\.shelfAct\(liveToken, it\.id, 'reopen', reopenBody\(it, liveToken === RTC\)\)/)
  for (const l of ['ko', 'en', 'es', 'fr', 'ja', 'zh-Hans', 'zh-Hant']) {
    const e = JSON.parse(readFileSync(new URL(`../src/i18n/${l}.json`, import.meta.url), 'utf8')).easy
    for (const k of [e.newChat, e.newAsk?.title, e.newAsk?.body, e.newAsk?.cancel, e.end?.sr, e.end?.more, e.end?.fresh, e.fresh?.title, e.fresh?.sub, e.progEmpty?.title, e.progEmpty?.sub, e.newBlocked?.title, e.newBlocked?.body, e.newBlocked?.resumeBody, e.fresh?.resumed, e.newBlocked?.show, e.newBlocked?.close]) assert.ok(typeof k === 'string' && k, l)
  }
})

import { dayLabel, outMatch, outName, outOpenable, outputAction, periodSince } from '../src/easyRules.ts'
test('저장소(1.4.1): 기간 칩·날짜 꼴·결과물 이름·찾기·열기', () => {
  const now = new Date(2026, 11, 13, 20, 0) // 일요일
  assert.equal(periodSince('all', now), null)
  assert.equal(periodSince('today', now)!.getTime(), new Date(2026, 11, 13).getTime())
  assert.equal(periodSince('week', now)!.getTime(), new Date(2026, 11, 7).getTime()) // 월요일 0시
  assert.equal(periodSince('month', now)!.getTime(), new Date(2026, 11, 1).getTime())
  const w = { today: (t: string) => `오늘 ${t}`, yesterday: '어제', date: () => '12월 10일', time: () => '19:20' }
  assert.equal(dayLabel(new Date(2026, 11, 13, 19, 20).toISOString(), now, w), '오늘 19:20')
  assert.equal(dayLabel(new Date(2026, 11, 12, 9).toISOString(), now, w), '어제')
  assert.equal(dayLabel(new Date(2026, 11, 10, 9).toISOString(), now, w), '12월 10일')
  assert.equal(dayLabel('x', now, w), '')
  assert.equal(outName({ kind: 'pr', title: '#42', url: 'https://github.com/a/b/pull/42' }), '#42')
  assert.equal(outName({ kind: 'file', path: 'notes/1.4.1.ko.md' }), '1.4.1.ko.md')
  assert.equal(outName({ kind: 'deploy', url: 'https://blog.example.com/' }), 'blog.example.com')
  assert.ok(outMatch({ kind: 'file', path: 'notes/a.md', chat: 'c0', project: 'app' }, 'APP'))
  assert.ok(!outMatch({ kind: 'file', path: 'notes/a.md', chat: 'c0' }, 'zz'))
  assert.equal(outOpenable({ kind: 'file', path: 'a.md' }), true)
  assert.equal(outOpenable({ kind: 'pr' }), false)
  assert.equal(outOpenable({ kind: 'file', path: 'a.md', ticket: 'R-01~abc' }), false)
  assert.equal(outOpenable({ kind: 'file', path: 'a.md', ticket: 'R-01~abc', session: 'R-01' }), true)
  assert.ok(isNewChat({ role: 'system', code: 'resume' })) // 이어서 하기 경계도 새 대화 경계
  assert.deepEqual(fromChatStart([{ seq: 1, role: 'user' }, { seq: 2, role: 'system', code: 'resume' }]).map((x) => x.seq), [2])
})
test('저장소 화면·이어서 하기·열기·직접 카드·빛·숨쉬기·같은 말 막힘(1.4.1)', () => {
  const easy = read('Easy.tsx'), store = read('EasyStore.tsx'), css = read('styles.css')
  // 서버 계약(검토 easy_store.go)
  assert.match(store, /call<EasyChatRow\[\]>\(liveToken, `\/api\/easy\/chats\?\$\{chatQ\}`\)/)
  assert.match(store, /call<EasyChatPage>\(liveToken, `\/api\/easy\/chats\/\$\{encodeURIComponent\(id\)\}`\)/)
  assert.match(easy, /const mark = \(seq: number\): EasyItem => \(from \? \{ seq, role: 'system', code: 'resume', chat: from\.id \} : \{ seq, role: 'system', code: 'new-chat' \}\)/)
  assert.match(easy, /tr\('easy\.store\.resumedFrom', \{ title: from \}\)/)
  assert.doesNotMatch(easy + store, /easy\.store\.tab|cabinLinks|cs-tabs/)
  assert.ok(easy.includes("key: 'tasks', icon: <ListChecks"))
  assert.ok(easy.includes("key: 'results', icon: <Archive"))
  assert.ok(easy.includes('{!inStore && compose}'))
  assert.ok(easy.includes('{inStore ? <div className="easy__body easy__body--store">{storeView(wide)}</div>'))
  assert.ok(store.includes("o.kind !== 'done'"))
  for (const path of ['글.md', 'A B.HTML', 'dir/file.pdf', '그림.png']) {
    assert.equal(outputAction(path, 'open', false), 'open')
    assert.equal(outputAction(path, 'open', true), 'preview')
    assert.equal(outputAction(path, 'reveal', false), 'reveal')
  }
  for (const path of ['file.md.command', 'a.sh', 'src/app.ts', 'no-extension']) {
    assert.equal(outputAction(path, 'open', false), 'preview')
  }
  assert.ok(easy.includes('api.openOutput(liveToken, sid, o.path, action)'))
  assert.ok(easy.includes('{inStore && failLine}'))
  assert.ok(easy.includes("readOutput(liveToken, sid, o.path ?? '')"))
  assert.ok(read('CabinLatest.tsx').includes("'/outputs/file?path=' + encodeURIComponent(path) + '&as=json'"))
  assert.doesNotMatch(easy, /<iframe/) // data: PDF 프레임은 CSP에 막힘 → Blob 주소 새 탭
  assert.match(easy, /window\.open\(url, '_blank', 'noopener'\)/)
  assert.match(easy, /const sid = o\.session \|\| o\.ticket \|\| chat\?\.assistant\?\.id/)
  assert.match(read('styles.css'), /\.easy__tabs \{ display: grid; grid-template-columns: repeat\(4, minmax\(0, 1fr\)\);/)
  // 직접 하는 일: direct·session, 칸 하나 「직접」, 자세히 보기는 비서 세션
  assert.match(easy, /steps\(c\.status\) \?\? \(c\.direct \? \{ names: \[tr\('easy\.direct\.step'\)\], now: 0 \} : null\)/)
  assert.match(easy, /onOpen\(c\.direct && c\.session \? c\.session : c\.ticket, c\.title\)/)
  assert.doesNotMatch(easy, /ticket === chat\?\.assistant\?\.id/) // ticket으로 직접을 짐작하지 않음
  // [중대 결정 보기]: 서버는 비서의 중대 결정 줄을 kind "gate"로 보냄(easy.go). 중대 결정은 승인 시트가 아니라 세션(Touch ID 길)
  assert.match(easy, /review\.find\(\(x\) => x\.assistant && x\.kind === 'gate'\) \?\? review\.find\(\(x\) => x\.assistant\)/)
  assert.doesNotMatch(easy, /x\.assistant && x\.kind === 'decide'/)
  assert.match(easy, /if \(r\) \{ if \(sheetable\(r\)\) openSheet\(r\); else open\(r\.sessionId, r\.title\) \}/)
  // 같은 말 막힘: 조용히 넘김
  assert.match(easy, /if \(r\.item && r\.hold !== 'dup'\)/)
  // 빛: 일하는 중·연결됨에서만, 빛이 흐르면 상태 아이콘 정지, 줄인 움직임은 농도만
  assert.match(easy, /const glow = !frozen && live && \(st === 'running' \|\| !!wrap\) && !!sp/) // 정리하는 중(1.4.1 ③)도 끝 칸에 빛
  assert.match(css, /@keyframes easyGlow \{ 0% \{ transform: translateX\(-100%\); \} 62%, 100% \{ transform: translateX\(250%\); \} \}/)
  assert.match(css, /animation: easyGlow 2\.66s cubic-bezier\(\.4, 0, \.2, 1\) infinite/)
  assert.match(css, /\.easy__step--live \{ animation: none; \}/) // 줄인 움직임: 정지 꼴(DESIGN 7c93e38)
  assert.doesNotMatch(css, /easyGlowSoft/)
  // 숨쉬기: 멈춘 그림일 때만, s는 없음, 줄인 움직임 정지
  // 숨쉬기: 반복 APNG(멈춘 그림이 된 뒤에만), s·줄인 움직임은 없음, 끄면 바퀴 끝에서 멈춘 그림으로. CSS 흉내는 지움
  const cj = read('Chajang.tsx')
  assert.match(cj, /const breathing = breathe && hasMotion\(plate\) && !reducedMotion\(\)/)
  assert.match(cj, /if \(!breathing \|\| shown\.kind !== 'still'\) return/)
  assert.match(cj, /motionBlob\(charSrc\(face, plate, dark, 'breathe'\)\)/)
  assert.match(cj, /if \(live && b && !motionPending\.current\) setShown\(\{ kind: 'breathe'/) // 한 번 동작이 끝난 뒤에만
  assert.match(cj, /motionPending\.current = true\n/)
  assert.match(cj, /const wait = BREATHE_MS - \(\(performance\.now\(\) - shown\.at\) % BREATHE_MS\)/)
  assert.doesNotMatch(css, /easyBreathe|chajang--breathe/)
  for (const l of ['ko', 'en', 'es', 'fr', 'ja', 'zh-Hans', 'zh-Hant']) {
    const e = JSON.parse(readFileSync(new URL(`../src/i18n/${l}.json`, import.meta.url), 'utf8')).easy
    for (const k of [e.store?.outputs, e.store?.search, e.store?.resume, e.store?.resumedFrom, e.store?.seeAll, e.store?.empty?.title, e.store?.none, e.store?.clear, e.direct?.working, e.direct?.step, e.open, e.showInFinder, e.macOnly]) assert.ok(typeof k === 'string' && k, l)
    assert.match(e.store.resumedFrom, /\{title\}/, l)
    assert.match(e.direct.working, /\{name\}/, l)
  }
})

import { roleLabels, workerOrder, workerStatus, workerSub } from '../src/easyRules.ts'
test('작업 세션 목록(1.4.1 DESIGN): 차례·역할 이름·줄 글·아이콘', () => {
  const rows = [
    { id: 'a', state: 'done', createdAt: '2026-12-13T10:00:00Z' },
    { id: 'b', state: 'queued', createdAt: '2026-12-13T10:01:00Z' },
    { id: 'c', state: 'working', createdAt: '2026-12-13T10:03:00Z' },
    { id: 'd', state: 'waiting', createdAt: '2026-12-13T10:05:00Z' },
    { id: 'e', state: 'working', createdAt: '2026-12-13T10:02:00Z' },
    { id: 'f', state: 'failed', createdAt: '2026-12-13T09:00:00Z' },
  ]
  assert.deepEqual(workerOrder(rows).map((x) => x.id), ['d', 'e', 'c', 'b', 'f', 'a']) // waiting → working → queued → 나머지, 같은 무리는 만든 때 순
  const w = { base: '담당', numbered: (n: number) => `담당 ${n}` }
  assert.deepEqual(roleLabels([{ role: '쓰기' }, { role: '검토' }, {}, { role: '검토' }, { role: ' ' }], w), ['쓰기', '검토', '담당', '검토 2', '담당 2'])
  assert.deepEqual(roleLabels([{ role: '담당' }, {}], w), ['담당', '담당 2']) // 빈 역할과 서버 「담당」은 같은 이름으로 센다
  const W = { working: '일하는 중', waiting: '답을 기다리는 중', queued: '차례를 기다림', done: '마침', stopped: '멈춤', failed: '멈춤 · 문제가 생김', archived: (s: string) => `보관됨 · ${s}`, finished: (s: string) => `마침 · ${s}` }
  const o = { agent: 'Codex', took: '3분' }
  assert.equal(workerSub({ id: 'x', agent: 'codex', state: 'working', doing: '바뀐 것 읽는 중' }, W, o), 'Codex · 바뀐 것 읽는 중 · 3분')
  assert.equal(workerSub({ id: 'x', agent: 'codex', state: 'working' }, W, o), 'Codex · 일하는 중 · 3분')
  assert.equal(workerSub({ id: 'x', agent: 'codex', state: 'queued' }, W, { agent: 'Codex', took: '' }), 'Codex · 차례를 기다림')
  assert.equal(workerSub({ id: 'x', agent: 'codex', state: 'failed' }, W, o), 'Codex · 멈춤 · 문제가 생김 · 3분')
  assert.equal(workerSub({ id: 'x', agent: 'codex', state: 'done', summary: '초안', shelved: true }, W, o), '보관됨 · 초안')
  assert.equal(workerSub({ id: 'x', agent: 'codex', state: 'done' }, W, { ...o, doneSay: '끝난 일 문장' }), '마침 · 끝난 일 문장')
  assert.equal(workerSub({ id: 'x', agent: 'codex', state: 'done' }, W, o), '마침')
  assert.deepEqual(['working', 'waiting', 'failed', 'queued', 'done', 'stopped'].map(workerStatus), ['running', 'needs', 'needs', 'queued', 'done', 'idle'])
})
test('작업 세션 목록 화면: 자리·돌아가기·들여다보기·일반 모드에서 보기(1.4.1)', () => {
  const easy = read('Easy.tsx'), wk = read('EasyWorkers.tsx'), app = read('App.tsx'), store = read('EasyStore.tsx'), css = read('styles.css')
  // 둘 이상이면 목록, 하나면 바로 세션(보관된 것은 보관함 항목)
  assert.match(easy, /const many = \(cardOf\(id\)\?\.workers \?\? 0\) >= 2/)
  assert.match(easy, /onOpen=\{\(id, title, n, shelved\) => open\(id, title, 'card', n != null \? \{ list: n >= 2, shelf: n < 2 && !!shelved \} : shelved \? \{ shelf: true \} : \{\}\)\}/)
  assert.match(store, /onOpen\(o\.ticket, outName\(o\), o\.workers, o\.shelved\)/)
  assert.ok(store.includes("outQ.set('excludeDone', '1')"))
  assert.match(store, /call<EasyOutRow\[\]>\(liveToken, `\/api\/easy\/outputs\?\$\{outQ\}`\)/) // 결과물도 서버 q
  // 서버 계약: GET /api/easy/cards/{ticket}/workers
  assert.match(wk, /call<Got>\(liveToken, `\/api\/easy\/cards\/\$\{encodeURIComponent\(ticket\)\}\/workers`\)\.then\(\(r\) => \{ if \(!stop\) \{ setRows\(r\?\.workers \?\? \[\]\); setCard\(r\?\.card \?\? null\)/) // {card, workers}
  assert.match(wk, /x\.state === 'done' \? x\.doneAt : x\.createdAt/) // startedAt 없음
  assert.match(wk, /doneSay: x\.id === \(cv\?\.ticket \?\? ticket\) \? cv\?\.summary : undefined/) // 카드 문장은 첫 일꾼에게만
  // 움직이는 것은 맨 위 일하는 중 줄 하나
  assert.match(wk, /const moving = list\.findIndex\(\(x\) => x\.state === 'working'\)/)
  assert.match(wk, /<StatusIcon status=\{s\} size=\{28\} still=\{i !== moving\} \/>/)
  assert.match(wk, /aria-label=\{tr\('easy\.wk\.peekRole', \{ role: roles\[i\] \}\)\}/)
  assert.doesNotMatch(wk, /Chajang/) // 과정 화면: 차장 없음
  // 들여다보기 → 「목록으로 돌아가기」(고른 줄 그대로), 목록 → 연 자리
  assert.match(easy, /parent: \{ \.\.\.p, at \}/)
  assert.match(easy, /if \(p\?\.parent\) return p\.parent/)
  assert.match(easy, /const backWord = peek\?\.parent \? tr\('easy\.wk\.backToList'\) : tr\('easy\.back'\)/)
  // 세션 화면 오른쪽 끝(일 이름 자리)에 「일반 모드에서 보기」, 목록 화면엔 일 이름
  assert.match(easy, /\{!peek\.list && onNormal && <button type="button" className="easy__toNormal" onClick=\{\(\) => onNormal\(peek\.id, !!peek\.shelf\)\}>\{tr\('easy\.wk\.toNormal'\)\}<\/button>\}/)
  assert.match(app, /onNormal=\{\(id, shelf\) => \{ setMode\('normal'\); if \(shelf\) \{ setShelfOpen\(id\); setView\('shelf'\) \} else if \(liveToken\) void openLive\(id\)/)
  assert.match(css, /\.wk__row \{ display: flex; align-items: center; gap: 12px; min-height: 64px;/)
  assert.match(css, /\.wk__peek\.btn \{ height: 44px; \}/)
  for (const l of ['ko', 'en', 'es', 'fr', 'ja', 'zh-Hans', 'zh-Hant']) {
    const k = JSON.parse(readFileSync(new URL(`../src/i18n/${l}.json`, import.meta.url), 'utf8')).easy.wk
    for (const n of ['title', 'role', 'roleN', 'peek', 'peekRole', 'backToList', 'toNormal', 'archived', 'finished', 'done', 'stopped', 'failed', 'loadFail']) assert.ok(typeof k?.[n] === 'string' && k[n], `${l} easy.wk.${n}`)
    assert.match(k.title, /\{n\}/, l); assert.match(k.roleN, /\{n\}/, l); assert.match(k.peekRole, /\{role\}/, l)
    assert.match(k.archived, /\{summary\}/, l); assert.match(k.finished, /\{summary\}/, l)
  }
})

test('메뉴바 알림으로 연 이지 화면: 권한·질문 → 승인 시트, 끝남 → 대화의 그 카드(DESIGN 「알림을 누르면 지금 모드의 자리로」)', () => {
  const easy = read('Easy.tsx'), app = read('App.tsx')
  // 메뉴바(Notifier → WebWindow.show(ticket:))는 /?ticket=<ticket>을 연다. 지우기는 App이 목록을 받은 뒤 하므로 Easy는 처음 그릴 때 읽어 둔다
  assert.match(easy, /const noteFor = useRef<string \| null>\(new URLSearchParams\(location\.search\)\.get\('ticket'\)\)/)
  assert.match(app, /const want = new URLSearchParams\(location\.search\)\.get\('ticket'\)/)
  assert.match(easy, /const r = review\.find\(\(x\) => x\.ticket === id \|\| x\.sessionId === id\)/)
  assert.match(easy, /if \(r\) \{ if \(r\.create\) goPick\(\); else if \(sheetable\(r\)\) openSheet\(r\); else open\(r\.sessionId, r\.title\); return \}/)
  assert.match(easy, /if \(cardOf\(id\)\) \{ setTab\('chat'\);/)
})

test('이지 모드 메뉴바 알림은 일 하나에 하나(1.4.1 DESIGN): 모드 브리지·카드 기준·바꿔 끼움·번호 숨김·7개 언어', () => {
  const mac = (f: string) => readFileSync(new URL(`../../mac/Sources/RailpunchBar/${f}`, import.meta.url), 'utf8')
  const nt = mac('Notifier.swift'), sb = mac('StatusBar.swift'), api = mac('API.swift'), ww = mac('WebWindow.swift')
  // 웹 → 앱: 모드(기기마다)를 알린다
  assert.match(read('App.tsx'), /useEffect\(\(\) => \{ postApp\(\{ type: 'mode', mode \}\) \}, \[mode\]\)/)
  assert.match(ww, /if body\["type"\] as\? String == "mode" \{ AppMode\.set\(body\["mode"\] as\? String\); return \}/)
  assert.match(ww, /static var easy: Bool \{ Feature\.easyEnabled && UserDefaults\.standard\.string\(forKey: key\) == "easy" \}/)
  // 이지 + 차장이 연 작업 세션만 묶고, 일반 모드·보통 세션은 그대로
  assert.match(api, /let easyWork: Bool\?/)
  assert.match(sb, /if AppMode\.easy && s\.easyWork == true \{ easyNotify\(s, \.ask\) \} else \{ notifier\.post\(s\) \}/)
  assert.match(sb, /if AppMode\.easy && s\.easyWork == true \{ easyNotify\(s, \.done\) \} else \{ notifier\.postDone\(s\) \}/)
  // 마침은 카드가 끝남일 때만(마지막 작업 세션), 답이 끝나면 그 카드에 기다리는 세션이 없을 때 거둠
  assert.match(sb, /if let card, card\.state != "done" \{/)
  assert.match(sb, /if let t = easyWaits\.removeValue\(forKey: id\), !easyWaits\.values\.contains\(t\) \{ notifier\.clearEasy\(t\) \}/)
  // 카드 찾기: 카드 ticket이 곧 첫 작업 세션, 둘 이상이면 일꾼 목록(서버 검토)
  assert.match(api, /send\("api\/easy\/today"\)/)
  assert.match(api, /send\("api\/easy\/cards\/\\\(c\.ticket\)\/workers"\)/)
  // 알림: 제목 일 이름, 본문 「{name} · …」, 같은 카드는 easy-<ticket>으로 바꿔 끼움, 누르면 /?ticket=<카드>
  assert.match(nt, /c\.title = Text\.truncate\(title, 60\)/)
  assert.match(nt, /String\(localized: "\\\(name\) · 확인할 것이 있습니다"\) : String\(localized: "\\\(name\) · 맡긴 일을 마쳤습니다"\)/)
  assert.match(nt, /add\(center, "easy-\\\(ticket\)", c\)/)
  // 누르면: 확인할 것은 물은 세션 번호(일꾼이 물어도 승인 시트), 마침은 카드
  assert.match(nt, /c\.userInfo = \["session": s\.id, "ticket": kind == \.ask \? s\.ticket : ticket\]/)
  const fn = nt.slice(nt.indexOf('func postEasy'), nt.indexOf('func clearEasy'))
  assert.doesNotMatch(fn.replace('kind == .ask ? s.ticket : ticket', ''), /s\.ticket|s\.agent|s\.title/) // 보이는 칸(제목·본문)에 세션 번호·에이전트 이름·세션 글은 싣지 않음
  const xs = JSON.parse(readFileSync(new URL('../../mac/Resources/Localizable.xcstrings', import.meta.url), 'utf8')).strings
  for (const k of ['차장', '%@ · 확인할 것이 있습니다', '%@ · 맡긴 일을 마쳤습니다']) for (const l of ['en', 'es', 'fr', 'ja', 'zh-Hans', 'zh-Hant']) {
    const v = xs[k]?.localizations?.[l]?.stringUnit?.value
    assert.ok(v, `${k} ${l}`); if (k !== '차장') assert.match(v, /^%@ · /, `${k} ${l}`)
  }
  // 차장 이름은 웹 easy.name과 같다
  for (const l of ['en', 'es', 'fr', 'ja', 'zh-Hans', 'zh-Hant']) assert.equal(xs['차장'].localizations[l].stringUnit.value, JSON.parse(readFileSync(new URL(`../src/i18n/${l}.json`, import.meta.url), 'utf8')).easy.name, l)
})

import { linkParts } from '../src/easyRules.ts'
test('사용자 결함(1.4.1): ① 목록 끝에서 화면 전체가 끌려 내려감 ② 결과물이 링크로 안 나옴', () => {
  const easy = read('Easy.tsx'), css = read('styles.css')
  // ① 이지 뿌리(.easy·자세히 보기 .easy__peek)도 일반(.app)처럼 html·body 스크롤과 고무줄을 막고, 안쪽 칸은 끝에서 바깥으로 이어 끌지 않는다
  assert.match(css, /html:has\(\.app\), html:has\(\.app\) body, html:has\(\.easy\), html:has\(\.easy__peek\) body, html:has\(\.easy\) body, html:has\(\.easy__peek\) \{ overflow: hidden; overscroll-behavior: none; \}/)
  assert.match(css, /\.easy__log, \.easy__side, \.easy__review--band, \.easy__sheet, \.store--one, \.store__listPane, \.store__detail, \.wk \{ overscroll-behavior: contain; \}/)
  assert.match(css, /\.wk \{ flex: 1; min-height: 0; overflow-y: auto;/) // 바깥이 막혔으니 작업 세션 목록은 스스로 스크롤
  // ② 차장 말 아래 결과물: 파일과 주소(아티팩트·PR·배포) 모두, 말 속 주소·마크다운 링크는 링크로
  assert.match(easy, /\(o\.kind === 'file' && o\.path\) \|\| \(o\.kind !== 'file' && o\.url && !inText\.has\(o\.url\)\)/)
  assert.match(easy, /if \(o\.kind !== 'file' && o\.url\) return \(/)
  assert.match(easy, /<p className="easy__sayText">\{rich\(it\.text \?\? ''\)\}<\/p>/)
  assert.deepEqual(linkParts('보고서: [‘운수 좋은 날’ 위상](https://claude.ai/artifact/Smo) 입니다.'), [{ text: '보고서: ' }, { text: '‘운수 좋은 날’ 위상', url: 'https://claude.ai/artifact/Smo' }, { text: ' 입니다.' }])
  assert.deepEqual(linkParts('여기 https://example.com/a?b=1. 끝'), [{ text: '여기 ' }, { text: 'https://example.com/a?b=1', url: 'https://example.com/a?b=1' }, { text: '. 끝' }])
  assert.deepEqual(linkParts('(https://github.com/x/y/pull/42)'), [{ text: '(' }, { text: 'https://github.com/x/y/pull/42', url: 'https://github.com/x/y/pull/42' }, { text: ')' }])
  assert.deepEqual(linkParts('「https://a.dev/x」'), [{ text: '「' }, { text: 'https://a.dev/x', url: 'https://a.dev/x' }, { text: '」' }])
  assert.deepEqual(linkParts('주소 없음'), [{ text: '주소 없음' }])
  assert.deepEqual(linkParts('위키 https://ko.wikipedia.org/wiki/A_(B).'), [{ text: '위키 ' }, { text: 'https://ko.wikipedia.org/wiki/A_(B)', url: 'https://ko.wikipedia.org/wiki/A_(B)' }, { text: '.' }]) // 주소 속 괄호는 남김
  assert.deepEqual(linkParts('(https://a.dev/A_(B))'), [{ text: '(' }, { text: 'https://a.dev/A_(B)', url: 'https://a.dev/A_(B)' }, { text: ')' }])
  assert.match(easy, /href=\{q\.url\} target="_blank" rel="noopener noreferrer"/)
})

import { reviewAgent, suggestChips, wrapTickets } from '../src/easyRules.ts'
test('정리하는 중·추천 칩·검토 맡기기(1.4.1 ③·④-2, 서버 R-726 계약)', () => {
  const easy = read('Easy.tsx'), css = read('styles.css')
  // ③ assistant.phase "wrapping"이면 대화 끝 글이 「결과를 정리하는 중」, 그 카드는 칸이 모두 찬 채 끝 칸 빛 + 차장 줄
  assert.match(easy, /const wrapping = replying && chat\?\.assistant\?\.phase === 'wrapping'/)
  assert.match(easy, /const typing = replying \|\| reviewing\n  const typingKey = wrapping \? 'easy\.wrapping' : reviewing \? 'easy\.reviewing' : 'easy\.replying'/) // 검토 기다림은 비서가 쉬어도 // 정리 > 검토 기다림 > 답을 씀
  assert.match(easy, /className=\{`easy__step easy__step--past\$\{i === last && glow \? ' easy__step--live' : ''\}`\}/)
  assert.match(easy, /tr\('easy\.wrapLine', \{ name: tr\('easy\.name'\) \}\)/)
  assert.match(easy, /const sp = wrap && sp0 \? \{ names: \[\.\.\.sp0\.names\.slice\(0, -1\), tr\('easy\.step\.wrap'\)\], now: sp0\.names\.length - 1 \} : sp0/)
  const items = [{ role: 'user' }, { role: 'card', ticket: 'A' }, { role: 'assistant', at: '2026-12-13T10:00:00Z' }, { role: 'card', ticket: 'B' }, { role: 'card', ticket: 'C' }]
  const cards = { A: { state: 'done', doneAt: '2026-12-13T09:00:00Z' }, B: { state: 'done', doneAt: '2026-12-13T10:05:00Z' }, C: { state: 'done', doneAt: '2026-12-13T10:06:00Z' } }
  assert.deepEqual(wrapTickets(items, cards), ['B', 'C']) // 마지막 말 뒤에 끝난 것만
  assert.deepEqual(wrapTickets([{ role: 'card', ticket: 'A' }, { role: 'card', ticket: 'B' }], { A: { state: 'done' }, B: { state: 'done' } }), ['B']) // 시각을 모르면 마지막 하나
  assert.deepEqual(wrapTickets([{ role: 'card', ticket: 'A' }], { A: { state: 'working' } }), [])
  // ④-2 검토 칩: 이름은 서버 review.agent만(화면이 짐작하면 실제 맡기는 쪽과 갈림, 검토), 없거나 모르는 값이면 칩 없음
  assert.equal(reviewAgent({ agent: 'codex', card: 'A' }), 'codex')
  assert.equal(reviewAgent({ agent: 'claude', card: 'A' }), 'claude')
  assert.equal(reviewAgent({ agent: 'gemini', card: 'A' }), '')
  assert.equal(reviewAgent(undefined), '')
  assert.match(easy, /const nextAgent = reviewAgent\(chat\?\.review\)/)
  // 추천 칩: 셋까지·같은 글 한 번·20자 넘으면 보이는 글만 말줄임(보내는 글은 그대로)
  const long = '가'.repeat(25)
  assert.deepEqual(suggestChips([' 표로 정리하기 ', '표로 정리하기', '', long, 'd', 'e']), [{ text: '표로 정리하기', label: '표로 정리하기' }, { text: long, label: '가'.repeat(19) + '…' }, { text: 'd', label: 'd' }])
  assert.deepEqual(suggestChips(undefined), [])
  assert.match(easy, /onChip=\{\(q\) => \{ dismiss\(settledSeq\); void sendText\(q\) \}\}/) // 새 경로 없이 POST /api/easy/message
  assert.match(easy, /call<\{ agent: string; card: string; queued: boolean \}>\(liveToken, '\/api\/easy\/review', \{ method: 'POST', body: JSON\.stringify\(chat\?\.review\?\.card \? \{ ticket: chat\.review\.card \} : \{\}\) \}\)/)
  assert.match(easy, /e\.status === 409 && e\.reason === 'no-agent'\) setFailed\(tr\('easy\.next\.noAgent'\)\)/)
  assert.match(easy, /e\.status === 404 && e\.reason === 'no-card'\) setFailed\(tr\('easy\.next\.noCard'\)\)/)
  assert.match(easy, /\{chips\.length > 0 && <span className="easy__chipsHead" aria-hidden>/) // 추천이 없으면 머리 없이 검토 칩 하나
  assert.match(css, /\.easy__chip \{[^}]*min-height: 32px;[^}]*border: 1px solid var\(--ink-2\); border-radius: 16px; background: var\(--paper-3\);/)
})

test('쓰는 중 점 셋·차장 선 말풍선·첫 인사 l(1.4.1 ①②⑥, DESIGN-ez5b)', () => {
  const easy = read('Easy.tsx'), css = read('styles.css')
  // ① 쓰는 중: 선 말풍선 꼴 안 점 셋(화면 읽기 숨김) + 글, 차장은 그 앞으로 옮겨 숨쉬기
  assert.match(easy, /\{typing && <Typing text=\{tr\(typingKey\)\} face=\{typingFace\} narrow=\{narrow\} live=\{!off\} \/>\}/)
  assert.match(easy, /face=\{\(spot === 'say' && !typingFace && it\.seq === lastSay\)/) // 한 화면에 차장 하나
  assert.match(easy, /<span className=\{`easy__dots\$\{sm \? ' easy__dots--sm' : ''\}`\} aria-hidden><i \/><i \/><i \/><\/span>/)
  assert.match(css, /\.easy__dots i \{ width: 6px; height: 6px; border-radius: 50%; background: var\(--ink-2\); opacity: \.3; animation: easyDot 1\.33s ease-in-out infinite; \}/)
  assert.match(css, /@media \(prefers-reduced-motion: reduce\) \{ \.easy__dots i \{ animation: none; \} \.easy__dots i:nth-child\(2\) \{ opacity: 1; \} \}/)
  assert.match(easy, /wrap && i === lines\.length - 1 \? <Dots sm \/>/) // ③ 카드 차장 줄은 작은 점 셋(지름 4)
  // ② 차장 말은 선 말풍선: 밝게 paper-3·어둡게 paper-2, steel-2 선, 차장 쪽 위 모서리만 4, 최대 78%
  assert.match(css, /\.easy__sayBody \{ min-width: 0; max-width: 78%;[^}]*padding: 10px 14px; background: var\(--paper-3\); border: 1px solid var\(--steel-2\); border-radius: 4px 16px 16px 16px; \}/)
  assert.match(css, /:root\[data-theme="dark"\] \.easy__sayBody \{ background: var\(--paper-2\); \}/)
  // ⑥ 새 대화 첫 인사: l 120 가운데, 내 첫 말을 보내면 l은 사라짐
  assert.match(easy, /\{face && <Chajang face="base" plate="l" size=\{120\} breathe=\{x\.breathe\} \/>\}/)
  assert.match(easy, /const fresh = freshChat\(chat\?\.items \?\? \[\]\) && !\(chat\?\.items \?\? \[\]\)\.some\(\(i\) => i\.role === 'user'\)/)
  assert.match(css, /\.easy__fresh \{ display: flex; flex-direction: column; gap: 12px; align-items: center; text-align: center;/)
})

test('상태 아이콘도 일하는 중엔 돎(12/13 밤 사용자 결정: 막대 빛과 함께, 움직임 줄이기면 정지)', () => {
  const easy = read('Easy.tsx'), summon = read('Summon.tsx')
  assert.match(easy, /<StatusIcon status=\{st\} size=\{32\} still=\{st === 'done' \|\| st === 'idle' \|\| !!frozen\} \/>/) // 카드 머리
  assert.match(easy, /<StatusIcon status=\{st\} size=\{28\} still=\{st === 'done' \|\| st === 'idle'\} \/>/) // 진행 줄
  assert.match(summon, /<StatusIcon status="running" size=\{20\} \/><\/span>\s*<span className="summon__progText"/) // 부름 창 진행 줄
  assert.match(read('styles.css'), /@media \(prefers-reduced-motion:reduce\)\{\.rpst \*\{animation:none!important\}\}/)
})

import { pickName } from '../src/easyRules.ts'
test('프로젝트 고르기 카드(DESIGN 「프로젝트 고르기 카드」, 서버 R-726 create)', () => {
  const easy = read('Easy.tsx'), css = read('styles.css')
  // 승인 시트에 넣지 않고 대화의 카드로, 「답하기」도 카드로
  assert.equal(sheetable({ kind: 'ask', create: { name: 'blog', choice: 2 } }), false)
  assert.equal(sheetable({ kind: 'ask' }), true)
  assert.match(easy, /if \(r\?\.create\) \{ goPick\(\); return \}/)
  assert.match(easy, /if \(!list\.length\) \{ if \(pickRow\) goPick\(\); return \}/)
  assert.match(easy, /if \(r\.create\) btns = <button type="button" className="btn btn--sm" onClick=\{\(\) => onSheet\(r\)\}>/)
  // 답은 지금 질문 답 그대로(choice), 이름을 고쳤을 때만 name. 오류는 코드별 화면 글(서버 글 싣지 않음)
  assert.match(easy, /isNew && name && name !== r\.create!\.name \? \{ choice, name \} : \{ choice \}/)
  assert.match(easy, /e\.status === 409 && e\.reason === 'project-exists'\) return 'exists'/)
  assert.match(easy, /e\.status === 400 && e\.reason === 'bad-name'\) return 'bad'/)
  assert.match(easy, /tr\(err === 'exists' \? 'easy\.pick\.exists' : 'easy\.pick\.badName'\)/)
  // 빈 이름이면 「만들기」 꺼짐, 경로 글은 입력을 따라감
  assert.equal(pickName('  가계부 '), '가계부')
  assert.equal(pickName('   '), '')
  assert.match(easy, /disabled=\{!nm \|\| busy !== null\}/)
  assert.match(easy, /if \(e\.key === 'Escape'\) \{ e\.preventDefault\(\); e\.stopPropagation\(\); setEditing\(false\); setName\(make\.name\); setErr\(null\) \}/) // Esc는 이름 고치기를 접고 제안 이름으로(검토 nit)
  assert.match(easy, /<span className="easy__pickPath">\{base \+ nm\}<\/span>/)
  assert.match(easy, /<span className="easy__pickPath">\{make\.dir \|\| base \+ make\.name\}<\/span>/) // 서버 dir
  // 고르면 그 줄 오른쪽 작은 점 셋, 답이 가면 한 줄로 접힘
  assert.match(easy, /\{busy === i \? <Dots sm \/> : <ChevronRight size=\{16\} aria-hidden className="easy__pickGo" \/>\}/)
  assert.match(easy, /\{picked\?\.after === it\.seq && <p className="easy__picked"><Check size=\{16\} aria-hidden \/>\{picked\.text\}<\/p>\}/)
  assert.match(css, /\.easy__pickPlus \{[^}]*width: 28px; height: 28px; border: 1px dashed var\(--ink-2\); border-radius: 6px;/)
  assert.match(css, /\.easy__pickErr svg \{ flex: none; color: var\(--stamp\); \}/) // 글자는 ink, 아이콘만 stamp
})

import { cabinTab } from '../src/easyRules.ts'
test('객실은 같은 메뉴 아래에서 기록과 상세 화면을 연다', () => {
  for (const page of ['today', 'chat', 'tasks', 'results'] as const) assert.equal(cabinTab(page), page)
  assert.equal(cabinTab('chats'), 'chat')
  assert.equal(cabinTab('progress'), 'tasks')
  assert.equal(cabinTab('outputs'), 'results')
})

test('객실 상단은 모드·탭·사용량과 설정을 유지하고 대화 동작은 본문에 둔다', () => {
  const easy = read('Easy.tsx')
  const header = easy.split('className="easy__head cabinHeader"')[1].split('</header>')[0]
  assert.match(header, /cabinBrand[\s\S]*easy__viewSeg[\s\S]*cabinAccount[\s\S]*usageLine[\s\S]*easy__gearW/)
  assert.doesNotMatch(header, /historyButton|askNew|secondary/)
  assert.match(easy, /cabinChatTools[\s\S]*historyButton[\s\S]*onClick=\{askNew\}/)
  assert.match(easy, /cabinTop[\s\S]*usageLine[\s\S]*onClick=\{onSettings\}/)
})

import { nextChoices, latestOutput } from '../src/easyRules.ts'
test('대화 끝 추천은 차장 문구를 우선하고 모자라는 자리만 채운다', () => {
  const fallback = ['요약', '예시']
  assert.deepEqual(nextChoices(undefined, fallback), suggestChips(fallback))
  assert.deepEqual(nextChoices([' 요약 ', '요약'], fallback), suggestChips(fallback))
  assert.deepEqual(nextChoices(['A','B','C'], fallback), suggestChips(['A','B','C']))
})
test('오른쪽은 현재 대화의 최근 결과만, 안전한 링크와 파일만 표시한다', () => {
  const start = { seq: 5, role: 'system', code: 'new-chat' }
  const file = { chat: 'c5', kind: 'file', path: 'a.md', at: '2026-12-15T01:00:00Z' }
  const say = { seq: 6, role: 'assistant', at: '2026-12-15T01:01:00Z', outputs: [{ kind: 'pr', url: 'https://example.com/pr' }] }
  assert.equal(latestOutput([start], [file]), file)
  assert.equal(latestOutput([start, say], [file])?.kind, 'pr')
  assert.equal(latestOutput([{ ...start, seq: 7 }], [file]), undefined)
  assert.equal(latestOutput([start], [{ chat:'c5', kind:'deploy', url:'javascript:bad()' }]), undefined)
})

test('진행 줄(1.4.1.1 S1): 일하는 중이고 진행 줄이 있을 때만, 할 일은 칸이 있을 때만', () => {
  const w = { kind: (k: string) => `k:${k}`, todo: (d: number, t: number) => `${d}/${t}`, since: () => '3분' }
  const at = '2026-12-17T03:00:00Z'
  assert.equal(actLine({ state: 'working', createdAt: at, act: { kind: 'web', at } }, w), 'k:web · 3분')
  assert.equal(actLine({ state: 'working', createdAt: at, act: { kind: 'write', at, done: 1, total: 2 } }, w), 'k:write · 1/2 · 3분')
  assert.equal(actLine({ state: 'working', act: { kind: 'run', at } }, w), 'k:run')
  assert.equal(actLine({ state: 'done', createdAt: at, act: { kind: 'web', at } }, w), '')
  assert.equal(actLine({ state: 'working', createdAt: at }, w), '')
})
