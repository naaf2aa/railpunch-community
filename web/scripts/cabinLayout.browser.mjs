// Run after the web build with PLAYWRIGHT_MODULE pointing to playwright/index.mjs.
// Serve only the local build through request interception. No live API or saved account.
import assert from 'node:assert/strict'
import { existsSync } from 'node:fs'
import { resolve, sep } from 'node:path'
import { pathToFileURL } from 'node:url'

const { chromium, webkit } = await import(pathToFileURL(process.env.PLAYWRIGHT_MODULE))
const dist = resolve('dist')
const sizes = [[320,568],[390,844],[568,320],[600,800],[760,900],[761,900],[768,1024],[844,390],[1024,768],[1440,900]]
for (const engine of [chromium, webkit]) {
  const browser = await engine.launch()
  try {
    for (const lang of ['ko','en','ja','fr','es','zh-Hans','zh-Hant']) {
      const page = await browser.newPage({ serviceWorkers: 'block', locale: 'ko-KR' })
      page.setDefaultTimeout(4000)
      await page.route('**/*', route => {
        const u = new URL(route.request().url())
        const file = resolve(dist, u.pathname === '/' ? 'index.html' : u.pathname.slice(1))
        return u.origin === 'http://localhost' && file.startsWith(dist + sep) && existsSync(file)
          ? route.fulfill({ path: file }) : route.abort()
      })
      await page.addInitScript(l => {
        localStorage.setItem('rp.mode','easy')
        localStorage.setItem('rp.lang',l)
      }, lang)
      await page.goto('http://localhost/')
      await page.locator('.cabinHeader').waitFor()
      for (const [width,height] of sizes) {
        await page.setViewportSize({width,height})
        const badge = page.locator('.cabinSwitch:visible .cabinBeta')
        await badge.first().waitFor()
        assert.ok(await badge.evaluate(el => {
          const b = el.getBoundingClientRect()
          const r = el.closest('button').getBoundingClientRect()
          return b.left >= r.left && b.right <= r.right && b.right <= innerWidth &&
            el.closest('button').nextElementSibling.querySelector('.cabinBeta') === null
        }), [engine.name(),lang,width,'Cabin beta'].join(' '))
        for (const [index,kind] of ['tasks','results'].entries()) {
          const tab = width <= 760 ? page.locator('#easy-tab-' + kind) : page.locator('.cabinHeader nav button').nth(index + 1)
          await tab.click()
          const shelf = page.locator('.cabinShelf')
          await shelf.waitFor()
          if (height <= 540) await shelf.locator('.cs-calendar').click()
          const problems = await shelf.evaluate(async el => {
            await document.fonts.ready
            const errors = []
            if (el.scrollWidth > el.clientWidth + 1) errors.push('overflow')
            const controls = [...el.querySelectorAll('.cs-top button, .cs-top label, .cs-week button, .cs-week strong, .cs-days button')]
              .filter(e => e.offsetWidth).map(e => e.getBoundingClientRect())
            for (const [i,r] of controls.entries()) {
              if (controls.slice(0,i).some(t => t.left < r.right - 1 && r.left < t.right - 1 && t.top < r.bottom - 1 && r.top < t.bottom - 1)) errors.push('overlap')
            }
            const action = el.querySelector('.cs-top .btn')
            const search = el.querySelector('.store__search')
            if (action && Math.abs(action.offsetTop - search.offsetTop) > 1) errors.push('orphan action')
            return errors
          })
          assert.deepEqual(problems, [], [engine.name(),lang,width,height,kind,problems].join(' '))
        }
      }
      // Switching from the cabin mounts the filters without remounting App.
      for (let i = 0; i < 2; i++) {
        await page.locator('.cabinBrand .cabinSwitch button').last().click()
        const eye = page.locator('.tabrow--slot .eyebtn')
        await eye.waitFor()
        for (const width of [1440, 768]) {
          await page.setViewportSize({ width, height: 860 })
          await eye.click()
          await page.locator('.tab--eye .tab__name').click()
          await page.evaluate(() => document.fonts.ready)
          await page.waitForFunction(() => {
            const row = document.querySelector('.tabrow--slot')
            const box = selector => row.querySelector(selector).getBoundingClientRect()
            return box('.eyebtn').left >= box('.tab__name').right && box('.eyebtn').right <= box('.cnt').left
          })
        }
        await page.locator('.bar__mode button').first().click()
      }
      console.log(engine.name(), lang, 'OK')
      await page.close()
    }
  } finally { await browser.close() }
}
