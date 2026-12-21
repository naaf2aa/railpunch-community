// 짝 맺기 전 언어 고르기(DESIGN): 다시 불러오지 않는 바꾸기의 순수 부분
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { LANG_KEY, gateController, langBus, latestOnly, resolveChoice, saveChoice } from '../src/i18n/langSwap.ts'

function fakeStore() {
  const m = new Map<string, string>()
  return { m, setItem: (k: string, v: string) => { m.set(k, v) }, removeItem: (k: string) => { m.delete(k) } }
}

test('저장값은 setLang과 같다: 언어는 rp.lang, 「기기 언어 따르기」는 지운다', () => {
  const s = fakeStore()
  saveChoice(s, 'fr')
  assert.equal(s.m.get(LANG_KEY), 'fr')
  saveChoice(s, 'auto')
  assert.equal(s.m.has(LANG_KEY), false)
  assert.equal(resolveChoice('auto', 'ko'), 'ko')
  assert.equal(resolveChoice('ja', 'ko'), 'ja')
})

test('빨리 두 번 고르면 늦게 고른 쪽만', () => {
  const t = latestOnly()
  const a = t.next(), b = t.next()
  assert.equal(t.stale(a), true)
  assert.equal(t.stale(b), false)
})

test('rtc.html 안내: 언어를 바꾸면 같은 자리에서 다시 그리고, 「그래도 이 브라우저에서」는 그대로 짝 맺기로 간다', async () => {
  const bus = langBus()
  const shown: string[] = []
  let lang = 'ko'
  let press: () => void = () => {}
  const p = gateController<string>({
    build: (onAnyway) => { press = onAnyway; return `box-${lang}` },
    mount: (n) => { shown.push(n) },
    replace: (old, n) => { shown[shown.indexOf(old)] = n },
    remove: (n) => { shown.splice(shown.indexOf(n), 1) },
    onLang: bus.on,
  })
  assert.deepEqual(shown, ['box-ko'])
  lang = 'fr'; bus.emit()
  assert.deepEqual(shown, ['box-fr']) // 두 개가 되지 않고 바뀐다
  press() // 새로 그린 상자의 단추
  assert.equal(await p, true)
  assert.deepEqual(shown, [])
  lang = 'ja'; bus.emit() // 푼 뒤에는 다시 그리지 않는다
  assert.deepEqual(shown, [])
})
