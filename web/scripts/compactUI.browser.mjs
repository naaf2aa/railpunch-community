// Run after the web build with PLAYWRIGHT_MODULE pointing to playwright/index.mjs.
// Serve only the local build through request interception. No live API or saved account.
import assert from 'node:assert/strict'
import { existsSync } from 'node:fs'
import { resolve, sep } from 'node:path'
import { pathToFileURL } from 'node:url'

const { chromium, webkit } = await import(pathToFileURL(process.env.PLAYWRIGHT_MODULE))
const dist = resolve('dist')
for (const engine of [chromium, webkit]) {
  const browser = await engine.launch()
  try {
    for (const lang of ['ko', 'en', 'ja', 'fr', 'es', 'zh-Hans', 'zh-Hant']) {
      const page = await browser.newPage({ serviceWorkers: 'block', viewport: {width: 768, height: 768}, reducedMotion: 'reduce' })
      page.setDefaultTimeout(5000)
      await page.route('**/*', route => {
        const u = new URL(route.request().url())
        const file = resolve(dist, u.pathname === '/' ? 'index.html' : u.pathname.slice(1))
        return u.origin === 'http://localhost' && file.startsWith(dist + sep) && existsSync(file)
          ? route.fulfill({path:file}) : route.abort()
      })
      await page.addInitScript(lang => {
        localStorage.setItem('rp.lang', lang)
        localStorage.setItem('rp.modeAsked','1')
        sessionStorage.setItem('rp.tourLater','1')
      }, lang)
      const load = async mode => {
        await page.evaluate(mode => localStorage.setItem('rp.mode',mode),mode)
        await page.reload()
        await page.evaluate(() => document.fonts.ready)
      }
      const name = engine.name() + ' ' + lang
      await page.goto('http://localhost/')
      await load('normal')
      await page.locator('.tk__hit').first().click()
      await page.locator('.detail__info').click({trial:true})
      assert(await page.locator('.detail__title').evaluate(e => e.clientWidth > 0), name + ' title')
      await page.locator('.bar__set').click()
      await page.locator('.stheme__slot').first().click()
      await page.locator('.stheme__picker').waitFor()
      assert(await page.locator('.settings').evaluate(e => e.scrollWidth <= e.clientWidth + 1), name + ' theme')
      await page.setViewportSize({width:320,height:568})
      await load('easy')
      await page.locator('.cabinTop .btn--icon').click()
      const label = page.locator('.eset__row:has(> .seg)').first()
      await label.waitFor()
      assert(await label.evaluate(e => e.querySelector('strong').getBoundingClientRect().bottom <= e.querySelector('.seg').getBoundingClientRect().top), name + ' label')
      await load('normal')
      await page.locator('.bar__brand').click()
      await page.locator('.dash__dockAsk').waitFor()
      for (const width of [320,360,375,390,430]) {
        await page.setViewportSize({width,height:568})
        await page.evaluate(() => document.fonts.ready)
        const dock = page.locator('.dash__dock')
        assert(await dock.evaluate(e => {
          const focus = document.querySelector('.dash__focus')
          return focus && focus.getBoundingClientRect().bottom <= e.getBoundingClientRect().top + 1 &&
            [...e.querySelectorAll('button')].every(b => b.scrollWidth <= b.clientWidth + 1)
        }), name + ' dock ' + width)
      }
      console.log(name, 'OK')
      await page.close()
    }
  } finally {
    await browser.close()
  }
}
