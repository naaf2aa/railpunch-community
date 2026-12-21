// node --test scripts/ui34.test.ts : 12/12 UI 개편 ③ 질문·권한 카드(DESIGN 「질문·권한 카드와 폴더 권한 기억」)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { canRemember, dirBlockKey, hasSuggest, permOptionsOf, permSummary, rememberFailKey, sessionScoped, splitPerm } from '../src/permCard.ts'
import type { PermOpt } from '../src/choices.ts'

const L = { allow: 'A', deny: 'D', denyWhy: 'W', allowSession: 'S', rememberDir: 'R', label: (o: PermOpt) => `L:${(o.items ?? []).join()}` }
const permissionOptions = (s: PermOpt[], api = true) => permOptionsOf(s, L, api)

const read = (p: string) => readFileSync(new URL(`../src/${p}`, import.meta.url), 'utf8')
const styles = read('styles.css')
const json = (l: string) => JSON.parse(read(`i18n/${l}.json`))
const block = (css: string, head: string) => {
  const i = css.indexOf(head + ' {')
  assert.ok(i >= 0, head)
  return css.slice(i, css.indexOf('}', i))
}

test('③ 띠 틀: paper-3, 위아래 danger-line, 옆 테두리·모서리 없음, 안쪽 10 16, 머리 13px 600 ink', () => {
  const b = block(styles, '.ask.band')
  assert.match(b, /padding: 10px 16px; border: 0; border-top: 1px solid var\(--danger-line\); border-bottom: 1px solid var\(--danger-line\); border-radius: 0;/)
  assert.match(b, /background: var\(--paper-3\)/)
  assert.match(b, /max-height: 40vh; overflow-y: auto;/)
  assert.match(block(styles, '.band__kind'), /font-size: 13px; font-weight: 600; color: var\(--ink\);/)
  assert.match(block(styles, '.band__wait'), /font-size: 12px; color: var\(--ink-2\);/)
  assert.match(styles, /@media \(max-width: 760px\) \{\n  \.ask\.band \{ padding: 12px 16px; flex-wrap: nowrap; \}/)
  assert.match(b, /flex-direction: column; flex-wrap: nowrap;/) // 휴대폰 옛 .ask wrap이 걸리면 줄 폭이 긴 대상 글자만큼 늘어난다
  // 글자·단추에 빨강을 쓰지 않는다
  for (const h of ['.band__kind', '.band__sum', '.pick', '.band__sub']) assert.doesNotMatch(block(styles, h), /stamp|danger/, h)
})

test('③ 번호 붙은 줄: 보조 버튼 꼴, 최소 36, 번호 상자 18, 모서리 6', () => {
  const p = block(styles, '.pick')
  assert.match(p, /min-height: 36px/)
  assert.match(p, /border: 1px solid var\(--btn-2-line\); border-radius: var\(--radius\); background: var\(--btn-2\);/)
  assert.match(block(styles, '.pick__n'), /width: 18px; height: 18px; border: 1px solid var\(--steel-3\); border-radius: 4px;/)
  assert.match(block(styles, '.pick--on'), /border: 1.5px solid var\(--ink\)/)
})

const O = (id: string, extra = {}) => ({ id, label: id, ...extra })

test('splitPerm: 늘 보이는 것은 허용 · (폴더 기억) · 거절, 더 보기는 제안 서버 차례 → 이유 적고 거절', () => {
  const r = splitPerm([O('allow', { primary: true }), O('always:0'), O('always:1'), O('remember:1', { remember: true }), O('deny'), O('deny-why')])
  assert.deepEqual(r.main.map((o) => o.id), ['allow', 'remember:1', 'deny'])
  assert.deepEqual(r.more.map((o) => o.id), ['always:0', 'always:1', 'deny-why'])
  assert.equal(hasSuggest([O('allow'), O('deny'), O('deny-why')]), false)
  assert.equal(hasSuggest([O('allow'), O('always:0'), O('deny'), O('deny-why')]), true)
  assert.equal(hasSuggest([O('allow'), O('allow-all'), O('deny')]), true) // 옛 디스패처 「이 주문 동안 허용」
})

test('제안 문구: 세션 범위 규칙·폴더만 「이번 요청 동안 계속 허용」 + 아래 줄', () => {
  assert.equal(sessionScoped({ kind: 'rules', scope: 'session', items: ['Bash(ls)'], text: '' }), true)
  assert.equal(sessionScoped({ kind: 'mode', scope: 'session', mode: 'acceptEdits', text: '' }), false)
  assert.equal(sessionScoped({ kind: 'rules', scope: 'localSettings', text: '' }), false)
  const opts = permissionOptions([
    { kind: 'rules', scope: 'session', items: ['Bash(git push:*)'], text: '' },
    { kind: 'rules', scope: 'localSettings', items: ['Bash(ls)'], text: '' },
  ])
  assert.deepEqual(opts.map((o) => o.id), ['allow', 'always:0', 'always:1', 'deny', 'deny-why'])
  assert.equal(opts[1].sub, 'Bash(git push:*)')
  assert.equal(opts[1].label, 'S'); assert.equal(opts[2].label, 'L:Bash(ls)')
  assert.equal(opts[2].sub, undefined)
})

test('폴더 기억: 서버가 rememberable:true를 실은 폴더 제안에만, 허용 바로 뒤', () => {
  assert.equal(canRemember({ kind: 'dirs', rememberable: true, text: '' }), true)
  assert.equal(canRemember({ kind: 'dirs', rememberable: false, text: '' }), false)
  assert.equal(canRemember({ kind: 'dirs', text: '' }), false) // 옛 서버
  assert.equal(canRemember({ kind: 'rules', rememberable: true, text: '' }), false)
  assert.equal(canRemember({ kind: 'dirs', rememberable: true, text: '' }, false), false)
  const opts = permissionOptions([{ kind: 'dirs', scope: 'session', items: ['~/dev/x'], rememberable: true, text: '' }])
  assert.deepEqual(opts.map((o) => o.id), ['allow', 'remember:0', 'always:0', 'deny', 'deny-why'])
  assert.equal(opts[1].remember, true)
  assert.deepEqual(permissionOptions([{ kind: 'dirs', scope: 'session', items: ['~/dev/x'], rememberable: true, text: '' }], false).map((o) => o.id), ['allow', 'always:0', 'deny', 'deny-why'])
  assert.deepEqual(splitPerm(opts).main.map((o) => o.id), ['allow', 'remember:0', 'deny'])
  assert.equal(rememberFailKey('dir-too-broad'), 'perm.dirTooBroad')
  assert.equal(rememberFailKey('dir-secret'), 'perm.dirSecret')
  assert.equal(rememberFailKey('dir-system'), 'perm.dirSystem')
  assert.equal(rememberFailKey('dirs-full'), null)
  // 웹 ApiError.reason에는 서버 reason(「too-broad」)이 code보다 먼저 담긴다
  assert.equal(rememberFailKey('too-broad'), 'perm.dirTooBroad')
  assert.equal(rememberFailKey('secret'), 'perm.dirSecret')
  assert.equal(rememberFailKey('system'), 'perm.dirSystem')
  assert.equal(rememberFailKey('inside'), null)
})

test('③ 문구 7개 언어(DESIGN 187999a)', () => {
  const want: Record<string, [string, string, string, string]> = {
    ko: ['이번 요청 동안 계속 허용', '이 프로젝트에서 계속 허용', '이 주문 동안 허용', '이 주문 동안 파일 수정을 허용했습니다.'],
    en: ['Always allow for this request', 'Always allow in this project', 'Allow for this order', 'File edits allowed for this order.'],
    ja: ['このリクエストの間は常に許可', 'このプロジェクトでは常に許可', 'この注文の間は許可', 'この注文の間、ファイル編集を許可しました。'],
    'zh-Hans': ['在此请求期间始终允许', '在此项目中始终允许', '本单期间允许', '本单期间已允许修改文件。'],
    'zh-Hant': ['在此請求期間一律允許', '在此專案中一律允許', '本單期間允許', '本單期間已允許修改檔案。'],
    es: ['Permitir siempre durante esta solicitud', 'Permitir siempre en este proyecto', 'Permitir durante este pedido', 'Ediciones de archivos permitidas durante este pedido.'],
    fr: ['Toujours autoriser pendant cette demande', 'Toujours autoriser dans ce projet', 'Autoriser pour cette commande', 'Modifications de fichiers autorisées pour cette commande.'],
  }
  for (const [l, [s, r, a, d]] of Object.entries(want)) {
    const j = json(l)
    assert.equal(j.perm.allowSession, s, l); assert.equal(j.perm.rememberDir, r, l)
    assert.equal(j.model.allowForThisRequest, a, l); assert.equal(j.useDispatcher.allowedForOrder, d, l)
  }
})

test('한 줄 요약: 서버 도구 종류·대상으로, 없으면 null(서버 text)', () => {
  assert.equal(permSummary(undefined), null)
  assert.equal(permSummary({ tool: 'other', target: 'x' }), null)
  assert.deepEqual(permSummary({ tool: 'edit', target: 'src/a.ts' }), { key: 'edit1', vars: {}, target: 'src/a.ts' })
  assert.deepEqual(permSummary({ tool: 'edit', target: 'a', targets: 3 }), { key: 'editN', vars: { n: 3 }, target: 'a', plus: 2 })
  assert.deepEqual(permSummary({ tool: 'edit', target: 'a', targets: 1 }), { key: 'edit1', vars: {}, target: 'a' })
  assert.equal(permSummary({ tool: 'bash', target: 'npm test\nls' })?.target, 'npm test')
  assert.equal(permSummary({ tool: 'web', target: 'https://example.com/a?b' })?.target, 'example.com')
  assert.equal(permSummary({ tool: 'read', target: '/etc/x', outside: false }), null)
  assert.equal(permSummary({ tool: 'read', target: '/etc/x', outside: true })?.key, 'read')
  assert.equal(permSummary({ tool: 'mcp', target: 'search' }), null)
  assert.deepEqual(permSummary({ tool: 'mcp', mcpServer: 'github', target: 'search' }), { key: 'mcp', vars: { server: 'github' }, target: 'search' })
  // 폴더 추가 제안이 실리면 기억할 수 있든 없든 폴더 문장(단추는 rememberable로 따로)
  assert.deepEqual(permSummary({ tool: 'bash', dir: '/Users/x/dev/shared/' }), { key: 'dir', vars: { folder: 'shared' }, target: '/Users/x/dev/shared/', folder: true })
  assert.equal(permSummary({ dir: '/a/b', dirs: [{ path: '/a/b', rememberable: false, reason: 'too-broad' }] })?.key, 'dir')
  assert.equal(dirBlockKey({ dirs: [{ path: '/', rememberable: false, reason: 'too-broad' }] }), 'perm.dirTooBroad')
  assert.equal(dirBlockKey({ dirs: [{ path: '/a', rememberable: false, reason: 'inside' }] }), null)
  assert.equal(dirBlockKey({ dirs: [{ path: '/a', rememberable: true }] }), null)
  // 7개 언어 모두 요약 문장이 있다
  for (const l of ['ko', 'en', 'ja', 'zh-Hans', 'zh-Hant', 'es', 'fr']) {
    const j = json(l)
    for (const k of ['edit1', 'editN', 'write', 'bash', 'read', 'web', 'mcp', 'dir', 'plus']) assert.ok(j.perm.sum[k], `${l} ${k}`)
    assert.match(j.perm.sum.mcp, /\{server\}/); assert.match(j.perm.sum.dir, /\{folder\}/); assert.ok(j.perm.dirNote)
  }
})

test('F 감사 고침: 폴더 카드 설명은 단추 앞(order 0), 까닭 줄은 끝, 문구 넷, 폴더 기억 두 번 누름 막기', () => {
  assert.match(block(styles, '.band__note'), /order: 0;/)
  assert.match(block(styles, '.band__note--end'), /order: 2;/)
  assert.equal(json('ja').perm.more, 'もっと見る')
  // en mcp는 F″에서 iOS iC 문장 「Allow the {server} tool?」로(아래 F″ 시험)
  assert.equal(json('zh-Hans').perm.sum.plus, ' 及另外 {n} 个')
  assert.equal(json('zh-Hant').perm.sum.plus, ' 及另外 {n} 個')
  const d = read('useDispatcher.ts')
  assert.match(d, /if \(remembering\.current\.has\(key\)\) return/)
  assert.match(d, /\.finally\(\(\) => remembering\.current\.delete\(key\)\)/)
})

test('F″: 요약 문구는 iOS iC와 같음, ja는 「フォルダー」로 통일(12/12 R-20)', () => {
  assert.equal(json('en').perm.sum.mcp, 'Allow the {server} tool?')
  assert.equal(json('en').perm.sum.dir, 'Allow access to the {folder} folder?')
  assert.equal(json('fr').perm.sum.mcp, 'Autoriser l’outil {server} ?')
  assert.equal(json('zh-Hans').perm.sum.edit1, '允许修改一个文件吗？')
  assert.equal(json('zh-Hant').perm.sum.dir, '允許使用 {folder} 資料夾嗎？')
  assert.equal(json('es').perm.sum.bash, '¿Ejecutar este comando?')
  assert.doesNotMatch(JSON.stringify(json('ja')), /フォルダ(?!ー)/)
})

test('④ 크기 단과 선 굵기 표(DESIGN 「큰 상태 아이콘」)', () => {
  const table: [number, number, number | null, number | null][] = [
    [14, 2.5, null, null], [16, 2.5, null, null], [18, 2.2, null, null], [20, 2, null, null],
    [24, 1.8, 1.4, 1.6], [28, 1.7, 1.3, 1.5], [32, 1.6, 1.2, 1.35], [48, 1.3, 1, 1.1],
  ]
  for (const [px, rail, ring, arc] of table) {
    const box = styles.match(new RegExp(`\\.rpst(?:\\.rpst)?--${px}\\{width:${px}px;height:${px}px([^}]*)\\}`))
    assert.ok(box, `${px} 크기`)
    if (ring !== null) assert.equal(box[1], `;--rp-ring:${ring};--rp-arc:${arc}`, `${px} 고리·호`)
    assert.match(styles, new RegExp(`\\.rpst--${px} \\.r\\{stroke-width:${rail}\\}`), `${px} 레일`)
  }
  // 14·16·18·20은 기본 고리 1.6 · 호 1.8
  assert.match(styles, /\.rpst \.ring\{stroke-width:var\(--rp-ring,1\.6\)\}/)
  assert.match(styles, /\.rpst \.arc\{stroke-width:var\(--rp-arc,1\.8\)\}/)
  // 고리·호 굵기는 속성값이 아니라 크기 변수로
  const icon = read('StatusIcon.tsx')
  assert.doesNotMatch(icon, /strokeWidth="/)
  assert.match(icon, /size\?: IconSize/)
  // 떼는 칸: 웹 Mac 20, 휴대폰 웹 28
  assert.match(styles, /@media \(max-width:760px\)\{\n  \.rpst\.rpst--tear\{width:28px;height:28px;--rp-ring:1\.3;--rp-arc:1\.5\}\n  \.rpst--tear \.r\{stroke-width:1\.7\}/)
})

test('④ 쓰는 자리 크기', () => {
  const has = (f: string, re: RegExp) => assert.match(read(f), re, `${f} ${re}`)
  has('DashFocusView.tsx', /status=\{t\.status\} size=\{24\}/) // 집중 칸 줄
  has('DashFocusView.tsx', /status="needs" size=\{32\} label/) // 확인 필요 띠 건
  has('DashFocusView.tsx', /fcol__icon"><StatusIcon status=\{status\} size=\{20\} still/) // 칸 머리
  has('DashFocusView.tsx', /fband__head" id="fband-head"><StatusIcon status="needs" size=\{20\} still/)
  has('DashFocusView.tsx', /status=\{st\} size=\{18\} still/) // 집계 줄 그대로
  has('Board.tsx', /status=\{g\.status\} size=\{20\}/) // 목록 묶음 머리
  has('Detail.tsx', /pill--bare"><StatusIcon key=\{t\.status\} status=\{t\.status\} size=\{20\}/) // 세션 머리줄
  has('NeedBand.tsx', /status="needs" size=\{24\}/) // 세션 화면 확인 필요 띠 머리
  has('Ticket.tsx', /size=\{20\} className="rpst--tear"/) // 떼는 칸
  has('Subagents.tsx', /still size=\{14\}/)
  // 빈 화면 48: 정지 그림 하나 + 범례
  const e = read('EmptyRail.tsx')
  assert.match(e, /status="running" size=\{48\} still/)
  assert.match(e, /dashboard\.emptyLegend/)
  assert.match(block(styles, '.erail__legend'), /font-size: 12px; color: var\(--ink-2\);/)
  // 한 화면에 하나: 대시보드 옆 목록(dashList)에는 그리지 않는다
  assert.match(read('App.tsx'), /none=\{tickets\.length === 0 && !dashList\}/)
})

test('④ 범례 7개 언어(R-43 안)', () => {
  const want: Record<string, string> = {
    ko: '점이 레일을 타면 일하는 중입니다', en: 'A dot riding the rail means Working', ja: '点がレールを走っていれば作業中です',
    'zh-Hans': '圆点沿轨道移动表示工作中', 'zh-Hant': '圓點沿軌道移動表示工作中', es: 'Si el punto recorre el riel, está Trabajando', fr: 'Un point qui roule sur le rail signifie « Au travail »',
  }
  for (const [l, v] of Object.entries(want)) assert.equal(json(l).dashboard.emptyLegend, v, l)
})

test('G: 폴더 설명 줄·Folder 아이콘은 폴더 카드(기억할 수 있는 폴더)일 때만, 폴더 문장은 dirs 제안이면 늘', () => {
  const b = read('NeedBand.tsx')
  assert.match(b, /const folderCard = !!sum\?\.folder && need\.options\.some\(\(o\) => o\.remember\)/)
  assert.match(b, /\{folderCard && <p className="band__note">\{tr\('perm\.dirNote'\)\}<\/p>\}/)
  assert.match(b, /\{folderCard && <Folder size=\{14\}/)
})

test('새 요청 단추 한 줄(12/13 사용자 「일본어 새 요청 버튼 글자 넘침」): 글은 꺾이지 않고, ⌥Space 칩은 들어갈 때만, 아래 줄은 새 요청이 남은 폭', () => {
  const css = read('styles.css')
  const app = read('App.tsx')
  assert.match(app, /<span className="bar__newLabel">\{tr\('app\.newRequest'\)\}<\/span>\s*<span className="bar__newKey"><kbd>⌥Space<\/kbd><\/span>/)
  assert.match(css, /\.bar__new \{ flex-wrap: nowrap; white-space: nowrap; padding: 0 12px; \}/)
  assert.match(css, /\.bar__newKey \{ flex: 1 1 0; min-width: 0; height: 20px; overflow: hidden; display: flex; flex-wrap: wrap;/)
  assert.match(css, /\.bar__newKey::before \{ content: ''; flex: 1 0 0; height: 20px; \}/) // 첫 줄 높이 0이면 꺾인 칩이 맨 위에 반쪽으로 보인다
  assert.match(css, /\.dash__dock \.dash__dockAsk \{ flex: 0 1 auto; \}/)
  // 칩이 숨어도 단축키는 title로. 괄호 꼴은 언어 값 안에(ko·ja 빈칸 없음, zh 전각, 검토)
  assert.match(app, /className="btn btn--primary bar__new" onClick=\{\(\) => setComposing\(true\)\} title=\{tr\('app\.newRequestTitle'\)\}/)
  const want: Record<string, string> = { ko: '새 요청(⌥Space)', en: 'New request (⌥Space)', ja: '新しいリクエスト(⌥Space)', 'zh-Hans': '新请求（⌥Space）', 'zh-Hant': '新請求（⌥Space）', es: 'Nueva solicitud (⌥Space)', fr: 'Nouvelle demande (⌥Space)' }
  for (const [l, v] of Object.entries(want)) assert.equal(JSON.parse(read(`i18n/${l}.json`)).app.newRequestTitle, v, l)
})

test('사이드바 seg 「셸 | 아카이브」 한 줄(12/13 ja 「アーカイブ」 꺾임): 두 칸 반반, 자리가 모자라면 아이콘만 빠짐', () => {
  const css = read('styles.css')
  const app = read('App.tsx')
  assert.match(app, /<span className="modesw__label">\{tr\('app\.shell'\)\}<\/span><RpIcon name="session" size=\{15\} aria-hidden \/>/)
  assert.match(app, /<span className="modesw__label">\{tr\('app\.archive'\)\}<\/span><RpIcon name="tickets" size=\{15\} aria-hidden \/>/)
  assert.match(css, /\.modesw \{ grid-template-columns: repeat\(2, minmax\(0, 1fr\)\); \}/)
  assert.match(css, /\.modesw__opt \{ flex-direction: row-reverse; flex-wrap: wrap; align-content: flex-start; overflow: hidden; white-space: nowrap;/)
  assert.match(css, /\.modesw__label \{ min-width: 0; line-height: 30px;/) // 글 줄이 칸 높이라 꺾인 아이콘은 칸 밖
})
