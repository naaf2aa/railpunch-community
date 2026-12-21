// node --test scripts/ui12Tokens.test.ts : 12/12 UI 개편 ② 다듬은 흑백 1단계(DESIGN 「12/12 UI 개편 1·2단계」)
// 토큰·버튼·굵기·빨간 글자 규칙이 CSS에서 되돌아가지 않게 지킨다.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'

const read = (p: string) => readFileSync(new URL(`../src/${p}`, import.meta.url), 'utf8')
const FILES = ['styles.css', 'rtc.css', 'termGlyphs.css', 'gate/gate.css', 'remote/remote.css']
const all = FILES.map((f) => [f, read(f)] as const)
const styles = read('styles.css')

/** 선택자 블록 하나(첫 번째)의 본문 */
const block = (css: string, head: string) => {
  const i = css.indexOf(head + ' {')
  assert.ok(i >= 0, head)
  return css.slice(i, css.indexOf('}', i))
}

test('다크 표면 네 단과 새 토큰', () => {
  const dark = block(styles.slice(styles.indexOf('color-scheme: dark') - 40), ':root[data-theme="dark"]')
  // 값은 ⑦ 관제탑 밤(12/12, DESIGN 「다크 값 옮기기」). danger-line·btn-danger-ink는 ② 그대로
  for (const [k, v] of Object.entries({ paper: '#0e1012', steel: '#15181b', 'paper-2': '#1d2126', 'paper-3': '#252a30', 'steel-2': '#2b3036', 'steel-3': '#555d66', rule: '#2b3036', ink: '#e9ecef', 'ink-2': '#9aa3ab', 'steel-ink': '#9aa3ab', muted: '#7c858d', btn: '#e9ecef', 'btn-ink': '#0e1012', 'danger-line': '#7a2e2a', 'sel-tint': '#15181b', 'code-bg': '#15181b', 'stub-done': '#1d2126', 'btn-2-hover': '#2e343b', 'btn-danger-ink': '#000000' })) {
    assert.match(dark, new RegExp(`--${k}: ${v};`), k)
  }
  const light = block(styles, ':root')
  for (const [k, v] of Object.entries({ 'paper-3': '#ffffff', 'btn-2': 'var\\(--paper-3\\)', 'btn-2-line': 'var\\(--steel-3\\)', 'btn-2-hover': '#f2f2f2', 'btn-danger-ink': '#ffffff', 'danger-line': '#e9a59e' })) {
    assert.match(light, new RegExp(`--${k}: ${v};`), k)
  }
  assert.match(light, /font-variant-numeric: tabular-nums;/)
  // 「어둡게는 paper-2로 올림」 덮어쓰기는 paper-3이 대신한다
  assert.doesNotMatch(styles, /\[data-theme="dark"\] \.(tour__bub|upd|shelp|btn--danger) /)
})

test('⑦ 관제탑 밤 빛: 다크에만, 정한 자리에만, 대비 높이기면 끔', () => {
  const dark = block(styles.slice(styles.indexOf('color-scheme: dark') - 40), ':root[data-theme="dark"]')
  assert.match(dark, /--glow-stamp: rgba\(255, 107, 98, 0\.55\);/)
  assert.match(dark, /--glow-green: rgba\(69, 212, 131, 0\.45\);/)
  assert.match(dark, /--glow-band: 0 0 16px rgba\(255, 107, 98, 0\.08\);/)
  assert.match(dark, /--edge-light: inset 0 1px 0 rgba\(255, 255, 255, 0\.07\);/)
  assert.match(dark, /--shadow-paper: [^;]*var\(--edge-light\);/) // ③ 떠 있는 것 위쪽 1px
  // ③ 그림자를 따로 쓰는 떠 있는 것(요청 창·시트, 떠 있는 메뉴, 업데이트 카드, ⌥Space 창)도 끝에 edge-light
  for (const head of ['order', 'order--over', 'floatmenu', 'upd', 'summon']) assert.match(styles, new RegExp(`\\n\\.${head} \\{[^}]*box-shadow: [^;]*var\\(--edge-light\\)`), head)
  const light = block(styles, ':root')
  assert.match(light, /--glow-stamp: transparent; --glow-green: transparent;/)
  assert.doesNotMatch(light, /--shadow-paper: [^;]*edge-light/)
  // 빛을 쓰는 규칙은 모두 다크 테마 아래에만 있고, 자리는 ① 다섯 · ② 띠
  const uses = [...styles.matchAll(/^([^\n{]*)\{[^}]*(?:var\(--glow-band\)|url\(#rp-glow-(?:stamp|green)\))/gm)].map((m) => m[1].trim())
  assert.ok(uses.length >= 3)
  for (const sel of uses) assert.ok(sel.startsWith(':root[data-theme="dark"]'), sel)
  const one = uses.filter((x) => /drop|rpst/.test(x)).join(' ')
  for (const at of ['.rpst--tear', '.frow__icon .rpst', '.fneed__icon .rpst', '.pill--bare > .rpst', '.band__kind > .rpst']) assert.ok(one.includes(at), at)
  for (const not of ['fband__head', 'fcol__icon', 'dash__asksHead', 'summon__lead', 'easy__cardHead', 'easy__work']) assert.ok(!uses.join(' ').includes(not), not)
  // WebKit은 SVG 안쪽 도형의 CSS drop-shadow를 그리지 않는다: 필터는 index.html의 SVG 필터로
  assert.doesNotMatch(styles, /drop-shadow\([^)]*--glow-/)
  const html = readFileSync(new URL('../index.html', import.meta.url), 'utf8')
  for (const id of ['stamp', 'green']) assert.match(html, new RegExp(`<filter id="rp-glow-${id}"[^>]*><feDropShadow [^>]*flood-color: var\\(--glow-${id}\\)`), id)
  assert.match(styles, /@media \(prefers-contrast: more\) \{\n  :root\[data-theme="dark"\] \{ --glow-stamp: transparent; --glow-green: transparent; --glow-band: 0 0 0 transparent; --edge-light: inset 0 0 0 transparent; \}/)
})

test('버튼: 보조 기본 36 · 작게 28, 아이콘 36 · 28, 600', () => {
  const btn = block(styles, '.btn')
  assert.match(btn, /min-height: 36px; padding: 0 14px;/)
  assert.match(btn, /border: 1px solid var\(--btn-2-line\); background: var\(--btn-2\);/)
  assert.match(btn, /font: 600 14px/)
  assert.match(block(styles, '.btn--sm'), /min-height: 28px; padding: 0 10px; font-size: 13px;/)
  assert.match(block(styles, '.btn--icon'), /min-height: 36px; width: 36px;/)
  assert.match(block(styles, '.btn--icon.btn--sm'), /min-height: 28px; width: 28px;/)
  // 휴대폰과 터치 화면(761px 넘는 iPad 포함)은 44 · 36
  assert.match(styles, /@media \(max-width: 760px\), \(pointer: coarse\) \{\n  \.btn \{ min-height: 44px; \}/)
  assert.match(block(styles, '.btn--danger'), /color: var\(--btn-danger-ink\)/)
  assert.doesNotMatch(read('remote/remote.css'), /btn--dangerGhost/) // 「위험 ghost」 없앰
})

test('굵기는 400 · 600 · 700(+상호 칩·로고 800)', () => {
  for (const [f, raw] of all) {
    const css = raw.replace(/@font-face \{[^}]*\}/g, '') // 글꼴 선언의 굵기 범위(100 900)는 화면 굵기가 아님
    for (const m of css.matchAll(/font(?:-weight)?: *(\d{3})\b/g)) {
      const w = Number(m[1])
      if (w === 800) {
        const head = css.slice(css.lastIndexOf('}', m.index) + 1, m.index) // 이 선언이 든 규칙의 선택자부터
        assert.ok(/bar__brand|rtc__brand/.test(head), `${f}: 800은 상호 칩·로고만 — ${head.trim().slice(0, 80)}`)
        continue
      }
      assert.ok([400, 600, 700].includes(w), `${f}: ${m[0]}`)
    }
  }
})

test('빨강은 글자에서 빼고 아이콘·선·위험 채움에만', () => {
  // 남김: 코드 diff 지운 줄, 보이지 않는 문자 표시, 그리고 아이콘(svg·__icon·__off·__mark·:hover 아이콘)
  const keep = /out__del|chg__code--del|d-del|decide__inv|svg|__icon|macchip__off|welcome__mark|card__del:hover|mem__del:hover|tk__off/
  for (const [f, css] of all) {
    for (const line of css.split('\n')) {
      if (!/(^|[^-])color: *var\(--stamp(-ink)?\)/.test(line)) continue
      assert.ok(keep.test(line), `${f}: ${line.trim().slice(0, 120)}`)
    }
  }
  // 위험 메뉴 항목의 빨간 아이콘을 덮어쓰는 줄이 없어야 한다(A2)
  assert.doesNotMatch(styles, /amenu__item--danger \.amenu__icon \{ color: inherit/)
  // 이미 빨간 아이콘이 있는 자리에는 CircleAlert를 겹쳐 붙이지 않는다(A2: MacChip WifiOff, 원격지 상태 점)
  // 이미 빨간 표시(WifiOff·상태 점·Lock·빨간 구멍)가 있는 클래스에는 CircleAlert를 붙이지 않는다(A2)
  assert.doesNotMatch(styles, /\.(tab__off|rlist__st--warn|lvl--pii|health__chip--bad)::before/)
  // 질문 고르기 단추(.askq__opt)는 ③에서 번호 붙은 줄(.pick, 최소 36·휴대폰 44)로 바뀌었다(scripts/ui34.test.ts)
  assert.doesNotMatch(styles, /\.askq__opt\b/)
  // stamp-tint 바탕 상자는 코드 diff 지운 줄과 펀치 구멍 고리에만
  for (const [f, css] of all) {
    for (const line of css.split('\n')) {
      if (!line.includes('var(--stamp-tint)') || line.trim().startsWith('--')) continue
      assert.ok(/chg__code--del|hole--needs/.test(line), `${f}: ${line.trim().slice(0, 120)}`)
    }
  }
})

test('① 세션 목록은 선 목록: 상자·모서리·반원 홈 없음, 줄 사이 0, 확인 필요는 위아래 danger-line', () => {
  const hit = block(styles, '.tk__hit')
  assert.doesNotMatch(hit, /mask|--notch|radius-lg/)
  assert.match(hit, /border: 0; border-radius: 0; background: transparent;/)
  assert.match(block(styles, '.tk'), /border-bottom: 1px solid var\(--steel-2\);/)
  assert.match(block(styles, '.board__list'), /gap: 0;/)
  assert.match(block(styles, '.board__head'), /border-bottom: 1px solid var\(--steel-3\);/)
  assert.match(block(styles, '.tk--needs'), /margin-top: -1px; border-top: 1px solid var\(--danger-line\); border-bottom-color: var\(--danger-line\);/)
  assert.match(block(styles, '.tk--sel .tk__hit, .tk--sel .tk__hit:hover'), /background: var\(--paper-2\); box-shadow: inset 0 0 0 1px var\(--ink\);/)
  assert.match(block(styles, '.tk--l .tk__text'), /-webkit-line-clamp: 2;/)
  assert.doesNotMatch(block(styles, '.tk--mark .tk__hit::before'), /radius/)
})

test('① 목록 줄에는 다섯 가지만: 배지·Mac 칩·태그·공들이기·서브에이전트 수·첨부·흐르는 글 없음', () => {
  const src = read('Ticket.tsx')
  const body = src.slice(src.indexOf('// 고르기 모드 동안 빠른 답 단추는'), src.indexOf('/** 티켓 번호 옆'))
  for (const x of ['<AgentBadge', '{chip}', '<TagChips', '<TierTag', '<SubagentCount', '<Paperclip', '<Marquee', '<SessionTags', 't.external']) assert.ok(!body.includes(x), x)
  for (const x of ['<AgentText', 'className="tk__no mono"', 'className="tk__proj"']) assert.ok(body.includes(x), x)
})

test('B′: 메시지 수는 보내기 전 확인만, 종이 색 줄도 hover 반응, 꺼짐 띠는 휴대폰·좁은 Mac 첫 쪽 맨 위', () => {
  const src = read('Ticket.tsx')
  assert.match(src, /t\.pending\?\.filter\(\(m\) => !m\.human && !m\.auto\)\.length/)
  assert.match(styles, /\.tk--tint:not\(\.tk--sel\) \.tk__hit:hover \{ box-shadow: inset 0 0 0 1px var\(--steel-3\); \}/)
  assert.match(block(styles, '.board__head'), /margin: 12px 0 0;/) // .board gap 4 + 12 = 묶음 사이 16
  const set = read('Settings.tsx')
  const general = set.slice(set.indexOf("case 'general'"), set.indexOf('id="set-screen"'))
  assert.match(general, /\{liveToken && \(phone \|\| !wide\) && <DecideSwitch liveToken=\{liveToken\} band \/>\}/)
  assert.match(read('gate/DecideSwitch.tsx'), /if \(!mac \|\| band\) return on \? null : <DecideOffBand phone=\{!mac\} \/>/)
})

test('B2: 「에이전트」 탭 점은 중대 결정 확인이 꺼졌을 때만, 읽기 이름·툴팁 「중대 결정 확인 꺼짐」', () => {
  const set = read('Settings.tsx')
  assert.match(set, /key: 'agents', label: tr\('settings\.tabAgents'\), icon: Gauge, dot: decideOn === false \? tr\('gate\.switchOffDot'\) : undefined/)
  assert.match(set, /useDecideOn\(liveToken && !phone \? liveToken : null\)/) // 휴대폰에는 「에이전트」 탭이 없다
  assert.match(read('gate/DecideSwitch.tsx'), /const \[on, setOn\] = useDecideOn\(liveToken\)/) // 스위치와 점이 같은 값
  const ko = JSON.parse(read('i18n/ko.json'))
  // 탭 단추 이름이 이미 「에이전트」라 점 이름에는 탭 이름을 넣지 않는다(두 번 읽힘, 12/12 화면 감사)
  assert.equal(ko.gate.switchOffDot, `${ko.gate.switchTitle} 꺼짐`)
  for (const l of ['en', 'ja', 'zh-Hans', 'zh-Hant', 'es', 'fr']) {
    const j = JSON.parse(read(`i18n/${l}.json`))
    assert.ok(j.gate.switchOffDot.includes(j.gate.switchTitle) && !j.gate.switchOffDot.includes(j.settings.tabAgents), l)
  }
})

test('D: 대시보드 「전체」 칸은 모서리 0·에이전트 글자·메시지 수는 보내기 전 확인 있을 때만, 세션 없는 프로젝트는 끝 한 줄', () => {
  const css = styles.slice(styles.indexOf('/* 12/12 ①-4 대시보드 「전체」'))
  assert.match(css, /\.dcell \{ border-radius: 0; \}/)
  assert.match(css, /\.dcell--mark::before \{ border-radius: 0; \}/)
  assert.ok(!styles.includes('.dcell__msg--wait') && !styles.includes('.dcell__msg--ask'))
  const dash = read('Dashboard.tsx')
  const cell = dash.slice(dash.indexOf('function DashCell'), dash.indexOf('interface Node'))
  assert.ok(!cell.includes('AgentBadge') && cell.includes('<AgentText agent={t.agent} className="dcell__agent" />'))
  assert.match(cell, /\{t\.msgPending \? <span className="dcell__msg num"/)
  assert.ok(!cell.includes('msgUnread') && !cell.includes('msgWaiting'))
  // 조용한 프로젝트: 세션 없는 프로젝트(기본 제외)는 끝으로, 펼치기 전에는 묶음을 그리지 않는다. 하나만 고른 프로젝트는 묶지 않는다
  assert.match(dash, /const quiet = shownProjects\.filter\(\(p\) => !p\.default && !live\.includes\(p\)\)/)
  assert.match(dash, /const order = solo \? quiet : quietOpen \? \[\.\.\.live, \.\.\.quiet\] : live/)
  assert.match(dash, /aria-expanded=\{quietOpen\}/)
})

test('E: 「전체」 칸에 Mac 칩·서브에이전트 수 없음(이름은 aria·title), 맨 위 확인 필요 목록은 선 목록 한 칸, 머리는 정지 상태 아이콘', () => {
  const dash = read('Dashboard.tsx')
  const cell = dash.slice(dash.indexOf('function DashCell'), dash.indexOf('interface Node'))
  assert.ok(!cell.includes('<MacChip') && !cell.includes('SubagentCount'))
  assert.match(cell, /aria-label=\{`\$\{t\.mac \? t\.mac\.name \+ ' · ' : ''\}/)
  assert.match(cell, /subagentsLabel\(t\.subagents\) : '', made\]/) // title에 서브에이전트 수
  assert.ok(!dash.includes('<Hole'))
  assert.match(dash, /<h2 className="dash__asksHead"><StatusIcon status="needs" size=\{20\} still \/>/)
  assert.match(block(styles, '.dash__asksList'), /grid-template-columns: minmax\(0, 1fr\); gap: 0;/)
})

test('C″: 휴대폰 「확인 필요 N」은 집중에서 띠와 같은 값, 띠 작업명도 목록 옆에서 Enter로 열림, 늦게 온 옛 스위치 값 막기, 나무 작은 줄 지움', () => {
  const dash = read('Dashboard.tsx')
  assert.match(dash, /onNeeds=\{setBandN\}/)
  assert.match(dash, /const needCount = focus \? bandN : asks\.length/)
  assert.match(dash, /\{needCount > 0 && \(/)
  assert.match(dash, /className="btn dash__dockAsk" aria-label=\{needLabel\}/)
  assert.match(dash, /className="dash__dockCount" aria-hidden>\{needCount\}/)
  const view = read('DashFocusView.tsx')
  const name = view.slice(view.indexOf('className="fneed__name"'), view.indexOf('</button>', view.indexOf('className="fneed__name"')))
  assert.match(name, /onKeyDown=\{listMode \? \(e\) => \{ if \(e\.key === 'Enter'\) \{ e\.preventDefault\(\); onOpen\(t\.id\) \} \} : undefined\} aria-pressed=\{isSel\(t\.id\)\}/)
  const sw = read('gate/DecideSwitch.tsx')
  assert.match(sw, /const late = \(\) => \(seq\.get\(token\) \?\? 0\) !== n/)
  assert.match(sw, /seq\.set\(liveToken, \(seq\.get\(liveToken\) \?\? 0\) \+ 1\)/)
  assert.ok(!read('Ticket.tsx').includes("if (size === 's') {") && !/\.tk--s(?![\w-])/.test(styles))
})

test('정리 E: 카드 글자 순수 함수는 cardText.ts(컴포넌트 파일은 컴포넌트만), SubagentCount 없음, 덮개·원격 동그라미 글자는 토큰', () => {
  const ticket = read('Ticket.tsx')
  for (const f of ['STATUS_LABEL', 'statusLabel', 'agentName', 'cardWhere', 'cardLabel', 'cardTime', 'hasAnswer']) {
    assert.ok(!new RegExp(`export (const|function) ${f}\\b`).test(ticket), f)
    assert.match(read('cardText.ts'), new RegExp(`export (const|function) ${f}\\b`), f)
  }
  assert.ok(!/import .* from '\.\/Ticket'/.test(read('cardText.ts'))) // 고리 없음
  assert.ok(!read('Subagents.tsx').includes('SubagentCount') && !styles.includes('tk__sub-n'))
  assert.match(styles, /--scrim: rgba\(23, 25, 27, 0\.32\);/)
  assert.ok(!styles.includes('rgba(23, 25, 27, 0.32);\n') || (styles.match(/rgba\(23, 25, 27, 0\.32\)/g) ?? []).length === 1)
  assert.match(read('remote/remote.css'), /\.rdot \{[^}]*color: var\(--on-line\);/)
})

test('좁은 목록 칸(R-389 900px): 번호·「·」·노선은 줄지 않고, 프로젝트·에이전트·상태 이름이 비율로 말줄임', () => {
  assert.match(styles, /\.tk--l \.tk__meta > \.agtext, \.tk--l \.tk__meta > \.stname \{ flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; \}/)
  assert.match(styles, /\.tk--l \.tk__meta > \.tk__no, \.tk--l \.tk__meta > \.tk__dot, \.tk--l \.tk__meta > \.line \{ flex: none; \}/)
  assert.match(styles, /\.tk--l \.tk__proj \{ flex: 0 1 auto; \}/)
  assert.match(styles, /\.tk__no \{ flex: none;/)
})

test('확인 필요 띠 건(.fneed)은 늘 좌우 안쪽 8: 고른 건 잉크 고리가 답 단추에 닿지 않게(실기 A2, ui35와 같은 값)', () => {
  assert.match(styles, /\.fneed \{ display: grid; grid-template-columns: minmax\(0, 1fr\) 296px; gap: 24px; align-items: start; padding: 12px 8px; \}/)
  assert.match(styles, /\.fneed--sel \{ box-shadow: inset 0 0 0 1px var\(--ink\); \}/)
})

test('사이드바 칸(사용자 12/13): 상태·프로젝트·원격지 같은 머리+접기, 눈은 「쉬는 중」 글자 뒤, 태그는 개수 없는 클라우드', () => {
  const app = read('App.tsx')
  assert.match(app, /const railHead = \(label: ReactNode, folded: boolean, flip: \(\) => void, foldTip: string, unfoldTip: string, sum: ReactNode\) =>/)
  assert.match(app, /localStorage\.getItem\('rp\.foldStatus'\) === '1'/)
  assert.match(app, /localStorage\.getItem\('rp\.foldProjects'\) === '1'/)
  assert.match(app, /railHead\(<span className="rail__label" aria-hidden>\{tr\('app\.status'\)\}<\/span>, fs, flipFoldStatus/)
  assert.match(app, /railHead\(<span className="rail__label" aria-hidden>\{tr\('app\.project'\)\}<\/span>, fp, flipFoldProjects/)
  assert.match(app, /const fs = foldStatus && !narrow, fp = foldProjects && !narrow, fr = foldRemotes && !narrow/)
  assert.match(app, /\{tr\('remote\.title'\)\}<\/span>, fr, flipFoldRemotes/)
  assert.match(app, /remotes\.filter\(\(r\) => !fr \|\| remoteF === r\.id\)/)
  assert.match(app, /if \(fs && !\(f\.id === filter && f\.id !== 'all'\) && !\(f\.id === 'needs' && n > 0\) && !\(f\.id === 'idle' && hideIdle\)\) return null/)
  assert.match(app, /\{f\.id === 'idle' && !narrow && <span className="tab__eyeslot" ref=\{alignIdleEye\} aria-hidden \/>\}/)
  assert.doesNotMatch(app, /<span className="tab__name">\{x\.name\}<\/span>\s*<Flap/)
  assert.match(styles, /\.tabrow--slot > \.eyebtn \{ position: absolute; left: var\(--eye-x\);/)
  assert.match(styles, /\.bar \.tabs--tags \{ flex-direction: row; flex-wrap: wrap;/)
  assert.match(styles, /\.rail__label, \.rail__head \{ display: none; \}/)
  const rcss = read('remote/remote.css')
  assert.doesNotMatch(rcss, /\.rail__labelBtn \{[^}]*font: inherit/)
})

test('고정 색은 토큰 블록에만(12/13 PaperTickets 1단계): :root 토큰 정의 밖 CSS에 #hex·rgba(숫자) 없음, 알파 마스크 값만 예외', () => {
  // src 아래 css를 모두 돈다(파일이 늘어도 빠지지 않게, 검토 nit ②). 마스크는 그 선언 값만 지우고 같은 줄의 나머지는 검사한다(nit ①)
  const dir = new URL('../src/', import.meta.url)
  const files = (readdirSync(dir, { recursive: true }) as string[]).filter((f) => f.endsWith('.css'))
  assert.ok(files.includes('styles.css') && files.includes('termGlyphs.css'))
  const tokenHead = /^:root(\[[^\]]+\]|:not\(\[[^\]]+\]\))*\s*\{/
  const left: string[] = []
  for (const f of files) {
    const text = read(f).replace(/\/\*[\s\S]*?\*\//g, (m) => m.replace(/[^\n]/g, ' '))
      .replace(/(?:-webkit-)?mask(?:-image)?\s*:[^;}]*/g, (m) => m.replace(/[^\n]/g, ' '))
    let inBlock = false
    text.split('\n').forEach((line, i) => {
      const s = line.trim()
      if (tokenHead.test(s) && s.endsWith('{')) { inBlock = true; return }
      if (inBlock) { if (s.startsWith('}')) inBlock = false; return }
      const one = s.match(/^:root(?:\[[^\]]+\]|:not\(\[[^\]]+\]\))*\s*\{(.*)\}\s*$/)
      if (one && one[1].split(';').every((d) => !d.trim() || d.trim().startsWith('--'))) return
      if (/#[0-9a-fA-F]{3,8}\b|rgba?\((?!var)[^)]*\)|hsla?\(/.test(line)) left.push(`${f}:${i + 1}`)
    })
  }
  assert.deepEqual(left, [])
  assert.match(styles, /--shade-rgb: 0 0 0;/)
  assert.match(styles, /--agent-cc-ink: #0a0a0a;/)
})

test('결정 꺼짐 띠(.gatedead)는 위아래 선만(12/13 사용자, iOS와 같은 꼴)', () => {
  const gate = read('gate/gate.css')
  assert.match(gate, /\.gatedead \{[^}]*border: 0; border-top: 1px solid var\(--danger-line\); border-bottom: 1px solid var\(--danger-line\); border-radius: 0;/)
})

test('PaperTickets 토큰(12/13): 밝게·어둡게가 DESIGN 「색 토큰」 표와 일치하며 모습 선택은 없다', () => {
  const design = readFileSync(new URL('../../DESIGN.md', import.meta.url), 'utf8')
  const sec = design.slice(design.indexOf('#### 색 토큰'), design.indexOf('#### 표면과 모티프'))
  const block = (head: string) => { const i = styles.indexOf(head + ' {'); assert.ok(i > 0, head); return styles.slice(i, styles.indexOf('\n}', i)) }
  const light = block(':root[data-look="paper"]:not([data-theme="dark"])')
  const dark = block(':root[data-look="paper"][data-theme="dark"]')
  const norm = (v: string) => v.replace(/\s+/g, ' ').trim()
  const has = (b: string, name: string, v: string) => assert.ok(norm(b).includes(`${name}: ${norm(v)};`), `${name}: ${v}`)
  let rows = 0
  for (const line of sec.split('\n')) {
    const cells = line.split('|').map((c) => c.trim())
    if (cells.length < 4 || !cells[1].startsWith('`--')) continue
    const vals = (c: string) => [...c.matchAll(/`([^`]+)`/g)].map((m) => m[1])
    const lv = vals(cells[2]), dv = vals(cells[3])
    if (!lv.length || !dv.length) continue // 「투명」 줄(빛 넷)은 아래에서 따로
    const head = cells[1].split('(')[0]
    const names = [...head.matchAll(/`(--[a-z0-9-]+)`/g)].map((m) => m[1])
    const alias = [...(cells[1].match(/\(= ([^)]*)/)?.[1] ?? '').matchAll(/`(--[a-z0-9-]+)`/g)].map((m) => m[1])
    names.forEach((n, i) => {
      has(light, n, lv[i]); has(dark, n, dv[i])
      if (names.length === 1) for (const a of alias) { has(light, a, lv[0]); has(dark, a, dv[0]) }
    })
    rows++
  }
  assert.ok(rows >= 28, `표 줄 ${rows}`)
  for (const b of [light, dark]) for (const g of ['--glow-stamp: transparent', '--glow-green: transparent']) assert.ok(b.includes(g))
  // 새 변수 셋은 paper 블록에만, data-look 선택자는 paper 하나뿐, Default 선택자에 data-look="default"를 쓰지 않는다
  assert.equal((styles.match(/--ticket:/g) ?? []).length, 2)
  assert.equal((styles.match(/--pt-shadow-card:/g) ?? []).length, 4) // 밝게·어둡게 + 대비 높이기 밝게·어둡게(끔)
  // 대비 높이기: 블록과 같은 선택자 꼴이어야 우선순위에서 이긴다(검토, 12/13)
  const hc = styles.slice(styles.lastIndexOf('@media (prefers-contrast: more)'))
  for (const sel of [':root[data-look="paper"]:not([data-theme="dark"]) {', ':root[data-look="paper"][data-theme="dark"] {']) {
    const line = hc.split('\n').find(l => l.trim().startsWith(sel)) ?? ''
    assert.ok(line.includes('--pt-shadow: none') && line.includes('--pt-shadow-card: none') && line.includes('--ink-2:'), sel)
  }
  assert.ok(!/^\s*:root\[data-look="paper"\] \{/m.test(hc), '대비 블록에 0,2,0 선택자를 쓰지 않는다')
  assert.deepEqual([...new Set(styles.match(/data-look="[a-z]+"/g))], ['data-look="paper"'])
  const html = read('../index.html')
  assert.match(html, /<html [^>]*data-look="paper"/)
  assert.ok(html.indexOf('<script src="/first-theme.js"></script>') > 0 && html.indexOf('/first-theme.js') < html.indexOf('</head>'))
  const th = read('theme.ts')
  assert.doesNotMatch(th, /rp\.look|lookPref|dataset\.look|LOOK_KEY/)
  assert.match(th, /postApp\(\{ type: 'look', look: 'paper', theme: resolvedTheme\(\), preference: themePref\(\) \}\)/)
  for (const color of ['#efece3', '#14130f']) assert.ok(html.includes(color) && th.includes(color))
  assert.doesNotMatch(read('settingsTabs.ts'), /lab:/)
  const set = read('Settings.tsx')
  assert.doesNotMatch(set, /LookRow|set-look|settings\.look|set-lab/)
  assert.ok(set.includes("tr('settings.theme')") && set.includes('setThemePref(id)'))
  for (const l of ['ko', 'en', 'es', 'fr', 'ja', 'zh-Hans', 'zh-Hant']) {
    const st = JSON.parse(read(`i18n/${l}.json`)).settings
    for (const k of ['lab', 'paperLook', 'paperLookHint', 'labNote', 'look', 'lookDefault', 'lookHint']) assert.equal(st[k], undefined, `${l} ${k}`)
  }
})

test('PaperTickets 스크롤 막대', () => {
  const styles = read('styles.css')
  // 표준 두 속성은 ::-webkit-scrollbar를 모르는 브라우저에만(걸리면 WebKit·Chromium이 webkit 길을 무시, 12/13 실측)
  assert.match(styles, /@supports not selector\(::-webkit-scrollbar\) \{\n\s*@media not \(forced-colors: active\) \{ \* \{ scrollbar-width: thin; scrollbar-color: var\(--scroll-thumb\) transparent; \} \}\n\}/)
  assert.equal((styles.match(/scrollbar-color:/g) ?? []).length, 1)
  assert.match(styles, /  ::-webkit-scrollbar-thumb \{ background: var\(--scroll-thumb\); background-clip: padding-box; border: 2px solid transparent; border-radius: 99px; \}/)
  // PaperTickets P2: 먹 막대(ink-2)·각진 끝·절취선 홈, 두 블록 모두(0,3,0)
  for (const sel of [':root[data-look="paper"]:not([data-theme="dark"]) {', ':root[data-look="paper"][data-theme="dark"] {']) {
    const b = styles.slice(styles.indexOf(sel), styles.indexOf('}', styles.indexOf(sel)))
    assert.match(b, /--scroll-thumb: var\(--ink-2\); --scroll-thumb-hover: var\(--ink\); --scroll-dash: #8[af]8[37]7[35];/, sel)
  }
  assert.match(styles, /\[data-look="paper"\] ::-webkit-scrollbar-thumb, \[data-look="paper"\]::-webkit-scrollbar-thumb \{ border-width: 3px; border-radius: 0; \}/)
  assert.match(styles, /::-webkit-scrollbar-track \{ background: linear-gradient\(var\(--scroll-dash\) 50%, transparent 0\) center \/ 1px 6px repeat-y; \}/)
  const hc = styles.slice(styles.lastIndexOf('@media (prefers-contrast: more)'))
  assert.equal((hc.match(/--scroll-thumb: var\(--ink\); --scroll-dash: var\(--ink-2\);/g) ?? []).length, 2)
  // 강제 색이면 webkit 길 규칙을 걸지 않는다
  assert.equal((styles.match(/@media not \(forced-colors: active\) \{/g) ?? []).length, 3)
})

test('이지 × PaperTickets 진행 카드, 프로그램 초점 고리 없음(12/13 점검 ②⑤)', () => {
  const styles = read('styles.css')
  assert.match(styles, /\[data-look="paper"\] \.easy__card \{ background: var\(--ticket\); border: 0; border-radius: var\(--radius-lg\); filter: var\(--pt-shadow\); \}/)
  // 승인 시트 제목(h2, 키 처리 없음)은 프로그램 초점이라 고리 없이. 키를 받는 카드(.askq 숫자 고르기·결정 카드)는 고리를 남긴다(개발총괄 12/13)
  assert.ok(!styles.includes('.easy__sheetQ:focus-visible'))
  assert.ok(styles.includes('.askq:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }'))
  assert.ok(read('gate/gate.css').includes('.ask.decide--big:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }'))
  assert.match(styles, /^:focus-visible \{ outline: 2px solid var\(--accent\); outline-offset: 2px; \}$/m) // 키보드 고리는 그대로
})

test('이지 승인 시트 위 띠 떼는 칸·가로 절취선·양옆 파임(PaperTickets, 12/13 DESIGN 「이지 승인 시트」)', () => {
  const styles = read('styles.css')
  // 감싸개는 그림자·테두리 자리
  assert.doesNotMatch(styles, /\.easy__sheetBox \{ display: contents; \}/)
  assert.match(read('EasySheet.tsx'), /<div className="easy__sheetBox">/)
  assert.match(styles, /\[data-look="paper"\] \.easy__sheetBox \{ display: block; position: relative; filter: var\(--pt-shadow-sheet\); --pt-ny: 58\.75px; --pt-nr: 8px; \}/)
  // 파임은 절취선 양끝(왼쪽 0·오른쪽 100%), 시트와 테두리 둘 다
  const notch = 'radial-gradient(circle var(--pt-nr) at 0 var(--pt-ny), #0000 98%, #000) left / 51% 100% no-repeat, radial-gradient(circle var(--pt-nr) at 100% var(--pt-ny), #0000 98%, #000) right / 51% 100% no-repeat'
  assert.equal(styles.split(`mask: ${notch};`).length - 1, 4) // -webkit-mask·mask × 시트·테두리
  assert.match(styles, /\[data-look="paper"\] \.easy__sheetHead \{ position: sticky; top: -20px; z-index: 1; margin: -20px -20px -6px; padding: 20px 20px 6px; background: var\(--paper-3\); border-bottom: 1\.5px dashed var\(--steel-3\); \}/)
  // 그림자 토큰: 두 블록에 하나씩 + 대비 높이기에서 끔
  assert.equal((styles.match(/--pt-shadow-sheet: drop-shadow/g) ?? []).length, 2)
  const hc = styles.slice(styles.lastIndexOf('@media (prefers-contrast: more)'))
  assert.equal((hc.match(/--pt-shadow-sheet: none;/g) ?? []).length, 2)
  // 머리 줄은 한 줄로(접히면 파임이 절취선에서 어긋남): 글은 줄임표, 끝 묶음은 줄지 않음
  assert.match(styles, /\[data-look="paper"\] \.easy__sheetWait \{ min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; \}/)
  assert.match(styles, /\[data-look="paper"\] \.easy__sheetEnd \{ flex: none; white-space: nowrap; \}/)
  assert.match(read('EasySheet.tsx'), /<span className="easy__sheetWait" title=\{tr\('easy\.waitingAnswer'\)\}>/) // 줄임표일 때 전체 글 툴팁
})

test('첫 화면에서 이전 모습은 읽지 않고 시스템·고정 밝기를 Mac에도 전달한다', async () => {
  const { runInNewContext } = await import('node:vm')
  for (const stored of [null, 'system', 'light', 'dark', 'unknown']) {
    for (const systemDark of [false, true]) {
      const dataset: Record<string, string> = {}
      const messages: unknown[] = []
      const keys: string[] = []
      const meta = [{ content: '#efece3' }, { content: '#14130f' }]
      runInNewContext(read('../public/first-theme.js'), {
        localStorage: { getItem(key: string) { keys.push(key); return stored } },
        matchMedia: () => ({ matches: systemDark }),
        document: { documentElement: { dataset }, querySelectorAll: () => meta },
        window: { railpunchApp: {}, webkit: { messageHandlers: { railpunch: { postMessage: (m: unknown) => messages.push(m) } } } },
      })
      const preference = stored === 'light' || stored === 'dark' ? stored : 'system'
      const theme = preference === 'system' ? (systemDark ? 'dark' : 'light') : preference
      assert.deepEqual(keys, ['rp.theme'])
      assert.equal(dataset.theme, theme)
      assert.deepEqual(JSON.parse(JSON.stringify(messages)), [{ type: 'look', look: 'paper', theme, preference }])
      assert.deepEqual(meta.map(m => m.content), preference === 'system' ? ['#efece3', '#14130f'] : Array(2).fill(theme === 'dark' ? '#14130f' : '#efece3'))
    }
  }
})
