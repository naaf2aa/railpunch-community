// 실행: BASE_URL=http://127.0.0.1:<시험 Vite 포트> node scripts/terminalClipboard.browser.mjs
// Playwright는 별도 개발 도구다. 필요하면 PLAYWRIGHT_MODULE에 index.mjs 절대 경로를 지정한다.
// 설치된 브라우저가 기본 경로와 다르면 CHROMIUM_EXECUTABLE / WEBKIT_EXECUTABLE로 지정한다.
// 실제 세션·서버 API는 사용하지 않는다. 네트워크는 시험 origin의 정적 모듈만 허용한다.
import assert from 'node:assert/strict'
import { appendFileSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { pathToFileURL } from 'node:url'
import { parseArgs } from 'node:util'

const { values: options } = parseArgs({ options: {
  'base-url': { type: 'string' }, 'playwright-module': { type: 'string' },
  'chromium-executable': { type: 'string' }, 'webkit-executable': { type: 'string' },
  browsers: { type: 'string' }, log: { type: 'string' },
} })
if (options.log) {
  writeFileSync(options.log, '')
  for (const method of ['log', 'error']) {
    const original = console[method].bind(console)
    console[method] = (...parts) => { original(...parts); appendFileSync(options.log, parts.join(' ') + '\n') }
  }
  process.on('uncaughtExceptionMonitor', (err) => appendFileSync(options.log, `${err.stack}\n`))
}
const base = new URL(options['base-url'] ?? process.env.BASE_URL ?? 'http://127.0.0.1:5181')
assert(['127.0.0.1', 'localhost'].includes(base.hostname) && base.port && base.port !== '4317', '별도 포트의 로컬 시험 origin만 허용한다')
const modulePath = options['playwright-module'] ?? process.env.PLAYWRIGHT_MODULE
const pw = await import(modulePath ? pathToFileURL(modulePath).href : 'playwright')
const transformed = async (path) => {
  const res = await fetch(new URL(path, base))
  assert(res.ok, `Vite 모듈을 읽지 못함: ${path}`)
  return res.text()
}
const [terminalSource, bootSource] = await Promise.all([transformed('/src/Terminal.tsx'), transformed('/src/boot.tsx')])
const reactURL = terminalSource.match(/from\s+["']([^"']*\/react\.js[^"']*)["']/)?.[1]
const rootURL = bootSource.match(/from\s+["']([^"']*\/react-dom_client\.js[^"']*)["']/)?.[1]
assert(reactURL && rootURL, 'Vite가 변환한 React 의존성 주소를 찾지 못함')

const fixture = `
import React from ${JSON.stringify(reactURL)};
import ReactDOM from ${JSON.stringify(rootURL)};
import {LiveTerminal} from '/src/Terminal.tsx';
import {CopySheet} from '/src/CopySheet.tsx';
import '/src/styles.css';
const state = window.clipboardFixture;
const ctl = {current:null};
const root = ReactDOM.createRoot(document.getElementById('root'));
function render(sheet=false) {
  root.render(React.createElement(React.Fragment,null,
    React.createElement('div',{style:{position:'fixed',inset:'10px',display:'flex',flexDirection:'column'}},
      React.createElement(LiveTerminal,{token:'test-only',sessionId:'TEST-1',codex:true,decideWait:!!state.decide,onExit:()=>{},ctl})),
    sheet ? React.createElement(CopySheet,{text:ctl.current.text(),onClose:()=>render()}) : null));
}
state.gate = value => { state.decide = value; render() };
state.showCopy = () => render(true);
state.focus = () => ctl.current.focus();
state.ready = () => !!ctl.current;
render();
`
const html = `<!doctype html><html lang="ko"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"></head><body><div id="root"></div>
<script type="module">import RefreshRuntime from '/@react-refresh'; RefreshRuntime.injectIntoGlobalHook(window); window.$RefreshReg$=()=>{}; window.$RefreshSig$=()=>type=>type; window.__vite_plugin_react_preamble_installed__=true;</script>
<script type="module" src="/__terminal_clipboard_fixture__.js"></script></body></html>`

async function openFixture(browser, mobile = false) {
  const context = await browser.newContext({ viewport: mobile ? { width: 390, height: 844 } : { width: 1000, height: 720 }, hasTouch: mobile, isMobile: mobile, locale: 'ko-KR' })
  await context.route('**/*', async (route) => {
    const url = new URL(route.request().url())
    if (url.origin !== base.origin) return route.abort()
    if (url.pathname === '/api/ws-ticket' && route.request().method() === 'POST') return route.fulfill({ json: { ticket: 'fixture' } })
    if (url.pathname.startsWith('/api/')) return route.abort()
    if (url.pathname === '/__terminal_clipboard_fixture__.html') return route.fulfill({ contentType: 'text/html', body: html })
    if (url.pathname === '/__terminal_clipboard_fixture__.js') return route.fulfill({ contentType: 'text/javascript', body: fixture })
    return route.continue()
  })
  await context.addInitScript((mobile) => {
    Object.defineProperty(navigator, 'platform', { configurable: true, value: mobile ? 'iPhone' : 'MacIntel' })
    const state = window.clipboardFixture = { sent: [], copied: [], copyEvents: [], clipboard: '붙여넣기\nsecond line' }
    document.addEventListener('copy', (e) => state.copyEvents.push({ text: e.clipboardData?.getData('text/plain'), prevented: e.defaultPrevented }))
    document.addEventListener('keydown', (e) => {
      if (e.metaKey && e.key.toLowerCase() === 'v') {
        state.pasteKeyPrevented = e.defaultPrevented
        e.preventDefault() // 시험 데이터는 아래 pasteEvent로 제공하고 OS 클립보드는 읽지 않는다.
      }
    })
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: {
      writeText: async (text) => { state.copied.push(text) }, readText: async () => state.clipboard,
    } })
    const NativeSocket = window.WebSocket
    class FixtureSocket {
      static CONNECTING = 0; static OPEN = 1; static CLOSING = 2; static CLOSED = 3
      readyState = 0
      constructor(url, protocols) {
        if (protocols === 'vite-hmr' || (Array.isArray(protocols) && protocols.includes('vite-hmr'))) return new NativeSocket(url, protocols)
        state.socket = this; setTimeout(() => { this.readyState = 1; this.onopen?.(new Event('open')) }, 0)
      }
      send(data) { if (typeof data !== 'string') state.sent.push(new TextDecoder().decode(data)); else state.size = JSON.parse(data) }
      close() { this.readyState = 3 }
    }
    window.WebSocket = FixtureSocket
    state.out = (text) => state.socket.onmessage({ data: new TextEncoder().encode(text).buffer })
    state.reset = () => { state.sent = []; state.copied = []; state.copyEvents = [] }
    state.pasteEvent = (text) => {
      const ev = new Event('paste', { bubbles: true, cancelable: true })
      Object.defineProperty(ev, 'clipboardData', { value: { files: [], getData: () => text } })
      document.querySelector('.xterm-helper-textarea').dispatchEvent(ev)
    }
    state.copyEvent = () => {
      const data = {}
      const ev = new Event('copy', { bubbles: true, cancelable: true })
      Object.defineProperty(ev, 'clipboardData', { value: { setData: (kind, text) => { data[kind] = text }, getData: (kind) => data[kind] ?? '' } })
      document.querySelector('.xterm-helper-textarea').dispatchEvent(ev)
      return { text: data['text/plain'], prevented: ev.defaultPrevented }
    }
  }, mobile)
  const page = await context.newPage()
  page.on('pageerror', (err) => console.error(`브라우저 오류: ${err.message}`))
  await page.goto(new URL('/__terminal_clipboard_fixture__.html', base).href)
  await page.waitForFunction(() => window.clipboardFixture?.ready?.() && window.clipboardFixture.socket?.readyState === 1)
  await page.evaluate(async () => {
    await Promise.all([document.fonts.load("400 14.5px 'RP Term'", '가a①'), document.fonts.load("700 14.5px 'RP Term'", '가a①')])
    await document.fonts.ready
  })
  await page.evaluate(() => window.clipboardFixture.out('\x1b[?1049h\x1b[?1002h\x1b[?1006h\x1b[?2004h\x1b[2J\x1b[HCOPY_THIS terminal 한국어\r\nsecond output line'))
  await page.waitForTimeout(100)
  return { context, page }
}

async function dragFirstWord(page, option = false) {
  const box = await page.locator('.xterm-screen').boundingBox()
  const { cols, rows } = await page.evaluate(() => window.clipboardFixture.size)
  assert(box && cols && rows, '터미널 크기를 받지 못함')
  const cell = box.width / cols, line = box.height / rows
  if (option) await page.keyboard.down('Alt')
  await page.mouse.move(box.x + cell * 0.1, box.y + line / 2)
  await page.mouse.down()
  await page.mouse.move(box.x + cell * 9.1, box.y + line / 2, { steps: 12 })
  await page.mouse.up()
  if (option) await page.keyboard.up('Alt')
  await page.waitForTimeout(50)
}
const state = (page) => page.evaluate(() => ({ sent: window.clipboardFixture.sent, copied: window.clipboardFixture.copied, copyEvents: window.clipboardFixture.copyEvents }))
const reset = (page) => page.evaluate(() => window.clipboardFixture.reset())
const settleLayout = (page) => page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))))
async function clearNormalSelection(page) {
  const box = await page.locator('.xterm-screen').boundingBox()
  const rows = await page.evaluate(() => window.clipboardFixture.size.rows)
  await page.mouse.click(box.x + 3, box.y + box.height / rows * 2.5)
  await settleLayout(page)
  assert.equal((await page.evaluate(() => window.clipboardFixture.copyEvent())).prevented, false, '시험 사이의 이전 선택을 지워야 함')
}
const sliderTop = (page) => page.locator('.xterm-scrollable-element > .scrollbar.vertical > .slider').evaluate((el) => el.getBoundingClientRect().top)
const waitForRows = async (page) => {
  await page.evaluate(() => window.clipboardFixture.out('\x1b[?1000l\x1b[?1002l\x1b[?1049l\x1b[2J\x1b[H' + 'COPY_THIS terminal 한국어\r\n' + Array.from({ length: 150 }, (_, i) => `ROW_${String(i).padStart(3, '0')}`).join('\r\n')))
  await page.locator('.term__select-hint').waitFor({ state: 'hidden' })
  await page.waitForTimeout(100)
}
const touchDragDown = (page) => page.locator('.term__screen').evaluate((el) => {
  const r = el.getBoundingClientRect()
  const event = (type, y) => {
    const ev = new Event(type, { bubbles: true, cancelable: true })
    const touch = { identifier: 1, target: el, clientX: r.left + r.width / 2, clientY: y }
    Object.defineProperties(ev, { touches: { value: [touch] }, targetTouches: { value: [touch] }, changedTouches: { value: [touch] } })
    el.dispatchEvent(ev)
  }
  event('touchstart', r.top + 100)
  event('touchmove', r.top + 220)
  event('touchstart', r.top + 220) // 관성 없이 이동한 거리만 검사한다.
})

for (const name of (options.browsers ?? process.env.BROWSERS ?? 'chromium,webkit').split(',')) {
  const type = pw[name]
  assert(type, `알 수 없는 브라우저: ${name}`)
  const executablePath = options[`${name}-executable`] ?? process.env[`${name.toUpperCase()}_EXECUTABLE`]
  const browser = await type.launch({ headless: true, ...(executablePath ? { executablePath } : {}), ...(name === 'chromium' ? { args: ['--disable-webgl'] } : {}) })
  try {
    const { context, page } = await openFixture(browser)
    try {
      await page.locator('.term__select-hint').waitFor({ state: 'visible' })
      await settleLayout(page)
      assert((await page.locator('.term__select-hint').innerText()).includes('⌥'), 'Mac 마우스 추적 안내에 Option 키를 보여야 함')
      await reset(page)
      await dragFirstWord(page)
      let got = await state(page)
      assert.equal(got.copied.length, 0, '일반 끌기는 앱의 마우스 입력으로 남아야 함')
      assert(got.sent.some((s) => s.startsWith('\x1b[<')), '일반 끌기의 SGR 마우스 신호가 없어짐')
      await reset(page)
      await dragFirstWord(page, true)
      got = await state(page)
      assert.equal(got.copied.at(-1), 'COPY_THIS', '마우스 추적 중에도 Option 끌기로 글을 골라 복사해야 함')
      assert.deepEqual(got.sent, [], 'Option 끌기는 앱에 마우스 신호를 보내면 안 됨')
      if (options.log) await page.screenshot({ path: join(dirname(options.log), `${name}-terminal.png`) })
      console.log(`${name}: 마우스 추적 중 일반 끌기·Option 끌기 통과`)

      await reset(page)
      await page.keyboard.press('Meta+c')
      got = await state(page)
      assert.deepEqual(got.sent, [], '고른 글이 있는 Cmd+C는 앱 입력으로 보내면 안 됨')
      assert(got.copied.includes('COPY_THIS') || got.copyEvents.some((e) => e.text === 'COPY_THIS' && e.prevented), '선택 후 Cmd+C는 클립보드에 고른 글을 써야 함')
      const menuBox = await page.locator('.xterm-screen').boundingBox()
      const menuSize = await page.evaluate(() => window.clipboardFixture.size)
      await page.locator('.xterm-screen').evaluate((el, point) => el.dispatchEvent(new MouseEvent('contextmenu', { button: 2, clientX: point.x, clientY: point.y, bubbles: true, cancelable: true })), { x: menuBox.x + 2 * menuBox.width / menuSize.cols, y: menuBox.y + menuBox.height / menuSize.rows / 2 })
      const copied = await page.evaluate(() => window.clipboardFixture.copyEvent())
      assert.deepEqual(copied, { text: 'COPY_THIS', prevented: true }, '브라우저·WebView 편집 메뉴의 copy 이벤트는 고른 글을 복사해야 함')
      console.log(`${name}: 선택 후 Cmd+C·편집 메뉴 copy 이벤트 통과`)

      await page.evaluate(() => window.clipboardFixture.out('\x1b[?1002l'))
      await page.locator('.term__select-hint').waitFor({ state: 'hidden' })
      await settleLayout(page)
      await page.waitForTimeout(30)
      await page.locator('.xterm-screen').click({ position: { x: 3, y: 30 } })
      await page.evaluate(() => window.clipboardFixture.out('\x1b[?1002h'))
      await page.locator('.term__select-hint').waitFor({ state: 'visible' })
      await settleLayout(page)
      await page.waitForTimeout(30)
      await reset(page)
      await page.keyboard.press('Meta+c')
      got = await state(page)
      assert.deepEqual(got.sent, ['\x03'], '고른 글이 없는 Cmd+C는 앱에 ETX 한 번을 보내야 함')
      console.log(`${name}: 선택 없는 Cmd+C 통과`)

      await reset(page)
      // OS 클립보드를 바꾸지 않으려고 네이티브 Cmd+V 뒤에 브라우저가 주는 paste 이벤트를 재현한다.
      // 키 처리기·paste 처리기·xterm의 bracketed paste를 함께 거친 바이트를 검사한다.
      await page.keyboard.press('Meta+v')
      assert.equal(await page.evaluate(() => window.clipboardFixture.pasteKeyPrevented), false, 'Cmd+V는 브라우저의 기본 paste 이벤트를 허용해야 함')
      await page.evaluate(() => window.clipboardFixture.pasteEvent('붙여넣기\nsecond line'))
      got = await state(page)
      assert.deepEqual(got.sent, ['\x1b[200~붙여넣기\rsecond line\x1b[201~'], '괄호 붙여넣기는 줄바꿈을 정리해 정확히 한 번 보내야 함')
      await reset(page)
      await page.evaluate(() => window.clipboardFixture.pasteEvent('safe\x1b[201~\nnext'))
      got = await state(page)
      assert.deepEqual(got.sent, ['\x1b[200~safe[201~\rnext\x1b[201~'], '제어 문자를 지운 뒤 괄호 붙여넣기로 보내야 함')
      console.log(`${name}: Cmd+V 붙여넣기·제어 문자 정리 통과`)

      await page.evaluate(() => window.clipboardFixture.out('\x1b[?2004l'))
      await page.waitForTimeout(30)
      await reset(page)
      await page.evaluate(() => window.clipboardFixture.pasteEvent('plain\ntext'))
      got = await state(page)
      assert.deepEqual(got.sent, ['plain\rtext'], '괄호 붙여넣기를 끈 앱에는 감싸지 않고 보내야 함')
      console.log(`${name}: 괄호 붙여넣기 모드 끄기 통과`)

      await page.evaluate(() => window.clipboardFixture.out('\x1b[?1002l\x1b[?1049l\x1b[2J\x1b[HCOPY_THIS terminal 한국어\r\nnormal output'))
      await page.locator('.term__select-hint').waitFor({ state: 'hidden' })
      await settleLayout(page)
      await clearNormalSelection(page)
      await reset(page)
      await dragFirstWord(page)
      got = await state(page)
      assert.deepEqual(await page.evaluate(() => window.clipboardFixture.copyEvent()), { text: 'COPY_THIS', prevented: true }, '일반 화면은 수정키 없이 끌어 골라 복사해야 함')
      assert.deepEqual(got.sent, [], '일반 화면의 끌기는 앱 입력이 아님')
      console.log(`${name}: 일반 화면의 끌기 복사·마우스 안내 숨김 통과`)

      await clearNormalSelection(page)
      await page.evaluate(() => window.clipboardFixture.out('\x1b[?1000h'))
      await page.locator('.term__select-hint').waitFor({ state: 'visible' })
      await settleLayout(page)
      await reset(page)
      await dragFirstWord(page, true)
      got = await state(page)
      assert.deepEqual(await page.evaluate(() => window.clipboardFixture.copyEvent()), { text: 'COPY_THIS', prevented: true }, 'DECSET 1000에서도 Option 끌기로 골라 복사해야 함')
      assert.deepEqual(got.sent, [], 'DECSET 1000의 Option 끌기는 앱 입력이 아님')
      console.log(`${name}: DECSET 1000의 Option 끌기 통과`)

      await page.evaluate(() => window.clipboardFixture.out('\x1b[?1049h\x1b[?1002h'))
      await page.waitForTimeout(50)
      const wheelBox = await page.locator('.xterm-screen').boundingBox()
      await page.mouse.move(wheelBox.x + wheelBox.width / 2, wheelBox.y + wheelBox.height / 2)
      await reset(page)
      await page.mouse.wheel(0, -120)
      await page.waitForTimeout(50)
      got = await state(page)
      assert.deepEqual(got.sent, ['\x1b[5~'], 'Codex 대체 화면에서 휠 위는 Page Up 한 번')
      await reset(page)
      await page.mouse.wheel(0, 120)
      await page.waitForTimeout(120)
      assert.deepEqual((await state(page)).sent, ['\x1b[6~'], 'Codex 대체 화면에서 휠 아래는 Page Down 한 번')
      console.log(`${name}: 대체 화면의 휠 위·아래 페이지 이동 통과`)

      const output = async text => {
        await page.evaluate(s => window.clipboardFixture.out(s), text)
        await page.waitForTimeout(120)
        await reset(page)
      }
      const wheel = async (...steps) => {
        await reset(page)
        for (const dy of steps) await page.mouse.wheel(0, dy)
        await page.waitForTimeout(180)
        return (await state(page)).sent
      }
      await output('\x1b[?1002l\x1b[?1000l')
      assert.deepEqual(await wheel(-120, -120), ['\x1b[5~', '\x1b[5~'], '마우스 추적 없는 대체 화면 연속 올리기')
      await output('\x1b[?1049l\x1b[2J\x1b[3J\x1b[H')
      assert.deepEqual(await wheel(120), ['\x1b[6~'], '마우스 추적과 기록 없는 일반 화면 내리기')
      await output('\x1b[?1002h')
      assert.deepEqual(await wheel(-120), ['\x1b[5~'], '기록 없는 일반 화면 올리기')
      await page.evaluate(() => window.clipboardFixture.gate(true))
      await page.waitForTimeout(100)
      assert.deepEqual(await wheel(120), [], '결정 대기 중 키 전송 금지')
      await page.evaluate(() => window.clipboardFixture.gate(false))
      const signal = msg => page.evaluate(m => window.clipboardFixture.socket.onmessage({data:JSON.stringify(m)}), msg)
      await signal({type:'ctl', owner:'test', you:false})
      assert.deepEqual(await wheel(-120), [], '조작권이 없으면 키 전송 금지')
      await signal({type:'ctl', owner:'test', you:true})
      await signal({type:'link', state:'offline'})
      assert.deepEqual(await wheel(120), [], '연결이 끊기면 키 전송 금지')
      await signal({type:'link', state:'online'})
      assert.deepEqual(await wheel(-120), ['\x1b[5~'], '연결 복귀 시 다시 정상 동작')
      console.log(`${name}: 추적 해제·연속 휠·기록 없음·결정 대기·조작권·연결 통과`)

      await waitForRows(page)
      const beforeWheel = await sliderTop(page)
      await reset(page)
      await page.mouse.wheel(0, -240)
      await page.waitForTimeout(250)
      assert((await sliderTop(page)) < beforeWheel, '마우스 추적이 없는 일반 화면은 휠로 기록을 스크롤해야 함')
      got = await state(page)
      assert.deepEqual(got.sent, [], '일반 화면의 휠을 앱 입력으로 보내면 안 됨')
      console.log(`${name}: 일반 화면 휠의 터미널 기록 스크롤 통과`)
      await page.evaluate(() => window.clipboardFixture.out('\x1b[?1002h\x1b[?1006h'))
      await page.locator('.term__select-hint').waitFor({ state: 'visible' })
      await reset(page)
      const tracked = await sliderTop(page)
      await page.mouse.wheel(0, -240)
      await page.waitForTimeout(200)
      const up = await sliderTop(page)
      assert(up < tracked, '마우스 추적 중에도 위로 이동')
      await page.mouse.wheel(0, 240)
      await page.waitForTimeout(200)
      assert((await sliderTop(page)) > up, '마우스 추적 중에도 아래로 이동')
      assert.deepEqual((await state(page)).sent, [], '일반 기록을 읽는 동안 앱에 입력하지 않음')
      console.log(`${name}: 마우스 추적 중 일반 화면 양방향 휠 통과`)
    } finally { await context.close() }

    const mobile = await openFixture(browser, true)
    try {
      assert.equal(await mobile.page.locator('.term__select-hint').isVisible(), false, '터치 화면은 데스크톱 수정키 안내를 숨겨야 함')
      await reset(mobile.page)
      await touchDragDown(mobile.page)
      let touchState = await state(mobile.page)
      assert(touchState.sent.some((s) => /^\x1b\[<64;/.test(s)), '마우스 추적 중 터치 끌기는 앱에 SGR wheel-up을 보내야 함')
      console.log(`${name}: 휴대폰 마우스 추적 중 터치의 앱 휠 입력 전달 통과`)
      await waitForRows(mobile.page)
      const beforeTouch = await sliderTop(mobile.page)
      await reset(mobile.page)
      await touchDragDown(mobile.page)
      await mobile.page.waitForTimeout(100)
      assert((await sliderTop(mobile.page)) < beforeTouch, '휴대폰 일반 화면은 터치 끌기로 기록을 스크롤해야 함')
      touchState = await state(mobile.page)
      assert.deepEqual(touchState.sent, [], '휴대폰 일반 화면의 터치 끌기를 앱 입력으로 보내면 안 됨')
      console.log(`${name}: 휴대폰 일반 화면 터치의 터미널 기록 스크롤 통과`)
      await mobile.page.evaluate(() => window.clipboardFixture.showCopy())
      const pre = mobile.page.locator('.copysheet__text')
      await pre.waitFor()
      const selected = await pre.evaluate((el) => {
        const style = getComputedStyle(el)
        const touch = { identifier: 1, target: el, clientX: 100, clientY: 100 }
        const ev = new Event('touchstart', { bubbles: true, cancelable: true })
        Object.defineProperties(ev, { touches: { value: [touch] }, targetTouches: { value: [touch] }, changedTouches: { value: [touch] } })
        el.dispatchEvent(ev)
        const range = document.createRange(); range.selectNodeContents(el)
        getSelection().removeAllRanges(); getSelection().addRange(range)
        return { userSelect: style.userSelect || style.webkitUserSelect, prevented: ev.defaultPrevented, text: getSelection().toString(), width: document.documentElement.scrollWidth }
      })
      assert.equal(selected.userSelect, 'text', '휴대폰 복사 창은 기본 텍스트 선택을 허용해야 함')
      assert.equal(selected.prevented, false, '복사 창의 길게 누르기 시작을 터미널이 막으면 안 됨')
      assert(selected.text.includes('COPY_THIS terminal 한국어'), '휴대폰 복사 창에 터미널 출력이 있어야 함')
      assert(selected.width <= 390, '좁은 화면에 가로 넘침이 생기면 안 됨')
      if (options.log) await mobile.page.screenshot({ path: join(dirname(options.log), `${name}-mobile-copy.png`) })
      console.log(`${name}: 휴대폰 폭 복사 창·기본 선택·touchstart 통과(운영체제 선택 손잡이는 실기 대상)`)
    } finally { await mobile.context.close() }
  } finally { await browser.close() }
}
