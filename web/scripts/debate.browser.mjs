// web 폴더에서 PLAYWRIGHT_MODULE=<playwright/index.mjs 경로> node scripts/debate.browser.mjs
// 브라우저 요청은 전부 가로챈다. 빌드할 때만 예시 객실에서 토론을 열도록 한다.
import assert from 'node:assert/strict'
import { build } from 'vite'
import { pathToFileURL } from 'node:url'
import { extname } from 'node:path'
const { chromium, webkit } = await import(pathToFileURL(process.env.PLAYWRIGHT_MODULE))
const { output } = await build({ logLevel:'error', build:{ write:false }, plugins:[{
  name:'debate-fixture', enforce:'pre', transform(src, id) {
    if (id.endsWith('/src/Easy.tsx')) return src.replaceAll('liveToken && chat?.debate && !sample && <CabinDebate connection={liveToken}', '<CabinDebate connection="fixture"')
  }
}] })
const files = new Map(output.map(x => ['/' + x.fileName, x.code ?? x.source]))
const types = { '.js':'text/javascript', '.html':'text/html', '.css':'text/css', '.svg':'image/svg+xml', '.png':'image/png', '.woff2':'font/woff2' }
for (const engine of [chromium, webkit]) {
  const browser = await engine.launch()
  try {
    for (const [width,height,lang] of [[320,568,'fr'],[568,320,'ko'],[1440,900,'ko']]) {
      const page = await browser.newPage({viewport:{width,height}, serviceWorkers:'block'})
      page.setDefaultTimeout(5000)
      let room = {status:'idle'}, starts = 0, stops = 0
      await page.route('**/*', async route => {
        const req = route.request(), {pathname,origin} = new URL(req.url())
        if (origin !== 'http://localhost') return route.abort()
        if (pathname === '/api/easy/debate' || pathname === '/api/easy/debate/stop') {
          if (req.method() === 'POST') {
            const data = req.postDataJSON()
            if (pathname.endsWith('/stop')) {
              assert.equal(data.id, room.id)
              room.status = 'stopped'
              stops++
            } else {
              assert.deepEqual(data, {topic:'A vs B', lang})
              starts++
              if (starts === 1) await new Promise(resolve => setTimeout(resolve, 400))
              room = {id:'example',topic:data.topic,status:'running', messages:[{agent:'claude',text:'<b>first</b>'}]}
            }
          }
          return route.fulfill({json:room})
        }
        const name = pathname === '/' ? '/index.html' : pathname
        return files.has(name) ? route.fulfill({body:files.get(name),contentType:types[extname(name)]}) : route.abort()
      })
      await page.addInitScript(l => { localStorage.setItem('rp.mode','easy');localStorage.setItem('rp.lang',l) }, lang)
      await page.goto('http://localhost/')
      await page.locator('.easy').waitFor()
      const nav = page.locator('.easy__tabs button')
      if (await nav.count()) await nav.nth(1).click()
      const trigger = page.locator('.debateTrigger:visible')
      await trigger.click()
      const panel = page.locator('.debateRoom'), input = panel.locator('textarea'), action = panel.locator('footer button')
      await input.fill(' ')
      assert(await action.isDisabled())
      await input.fill('한'.repeat(501))
      assert(await action.isDisabled())
      await input.fill(' A vs B ')
      await action.click()
      await panel.locator('header button').click()
      await trigger.click()
      await panel.locator('article').waitFor()
      assert.equal(await panel.locator('article p').textContent(), '<b>first</b>')
      assert(await panel.evaluate(e => e.scrollWidth <= e.clientWidth + 1))
      await panel.locator('header button').click()
      await trigger.click()
      await panel.locator('article').waitFor()
      await action.click()
      await input.waitFor()
      assert.equal(stops, 1)
      await input.fill('A vs B')
      await action.click()
      await input.waitFor({state:"hidden"})
      await panel.locator('article').waitFor()
      room.messages.push({agent:'codex',text:'second'})
      room.status = 'done'
      await input.waitFor()
      assert.equal(await panel.locator('article').count(), 2)
      assert.equal(starts, 2)
      await page.keyboard.press('Escape')
      await panel.waitFor({state:'hidden'})
      assert(await trigger.evaluate(e => e.closest('header').scrollWidth <= e.closest('header').clientWidth + 1))
      console.log(engine.name(), width, lang, '통과')
      await page.close()
    }
  } finally { await browser.close() }
}
