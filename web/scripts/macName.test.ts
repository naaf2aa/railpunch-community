// node --test scripts/macName.test.ts : 문구 속 Mac 이름(1.2.0)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { isHere, macLabel, namedKey, upFirst } from '../src/macLabel.ts'

test('이 Mac이면 here, 메뉴는 16자 넘으면 말줄임', () => {
  assert.equal(macLabel(null, '이 Mac'), '이 Mac')
  assert.equal(macLabel({ name: '짧은 이름' }, '이 Mac', true), '짧은 이름')
  assert.equal(macLabel({ name: '아주아주긴이름의맥북프로열여섯자넘음' }, '이 Mac', true).length, 16)
  assert.equal(macLabel({ name: '아주아주긴이름의맥북프로열여섯자넘음' }, '이 Mac'), '아주아주긴이름의맥북프로열여섯자넘음')
  assert.equal(upFirst('this Mac health'), 'This Mac health')
  assert.equal(macLabel({ name: '' }, '이 Mac'), '이 Mac') // 이름이 빈 일꾼은 이 Mac으로
  assert.equal(isHere({ name: 'mini' }), false) // 사용자가 지은 이름에는 대문자 올리기를 쓰지 않음
})

test('named 글은 7개 언어 모두 있고 {name} 자리가 있다(sound는 이름 없음)', () => {
  for (const l of ['ko', 'en', 'es', 'fr', 'ja', 'zh-Hans', 'zh-Hant']) {
    const d = JSON.parse(readFileSync(new URL(`../src/i18n/${l}.json`, import.meta.url), 'utf8'))
    for (const k of ['menu.needLive', 'health.macState', 'quickRequest.macAlwaysNew']) {
      const [a, b] = namedKey(k).split('.')
      assert.match(d[a][b], /\{name\}/, `${l} ${k}`)
    }
    assert.doesNotMatch(d.named.sound_downHint, /\{name\}/)
  }
})
