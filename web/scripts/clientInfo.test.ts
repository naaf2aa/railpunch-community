// 짝 맺기 "client": UA에서 OS·브라우저 이름만(서버가 받는 이름 그대로), 모르면 뺌
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { clientField } from '../src/clientInfo.ts'

const UA = {
  iphoneSafari: 'Mozilla/5.0 (iPhone; CPU iPhone OS 26_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.1 Mobile/15E148 Safari/604.1',
  iphoneChrome: 'Mozilla/5.0 (iPhone; CPU iPhone OS 26_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/142.0.0.0 Mobile/15E148 Safari/604.1',
  ipadDesktop: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.1 Safari/605.1.15',
  galaxySamsung: 'Mozilla/5.0 (Linux; Android 15; SM-S938N) AppleWebKit/537.36 (KHTML, like Gecko) SamsungBrowser/28.0 Chrome/130.0.0.0 Mobile Safari/537.36',
  androidChrome: 'Mozilla/5.0 (Linux; Android 15; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Mobile Safari/537.36',
  winEdge: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36 Edg/142.0.0.0',
  macFirefox: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:145.0) Gecko/20100101 Firefox/145.0',
  winWhale: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/138.0.0.0 Whale/4.33.325.17 Safari/537.36',
  linuxOpera: 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Safari/537.36 OPR/125.0.0.0',
  cros: 'Mozilla/5.0 (X11; CrOS x86_64 16181.61.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36',
}

test('짝 기기 client: UA에서 OS·브라우저 이름만', () => {
  assert.deepEqual(clientField(UA.iphoneSafari, 5), { client: { os: 'iOS', browser: 'Safari' } })
  assert.deepEqual(clientField(UA.iphoneChrome, 5), { client: { os: 'iOS', browser: 'Chrome' } })
  // iPadOS Safari는 Mac UA: 터치 수로 가른다. 터치 없으면 Mac
  assert.deepEqual(clientField(UA.ipadDesktop, 5), { client: { os: 'iPadOS', browser: 'Safari' } })
  assert.deepEqual(clientField(UA.ipadDesktop, 0), { client: { os: 'macOS', browser: 'Safari' } })
  assert.deepEqual(clientField(UA.galaxySamsung, 5), { client: { os: 'Android', browser: 'Samsung Internet' } })
  assert.deepEqual(clientField(UA.androidChrome, 5), { client: { os: 'Android', browser: 'Chrome' } })
  assert.deepEqual(clientField(UA.winEdge), { client: { os: 'Windows', browser: 'Edge' } })
  assert.deepEqual(clientField(UA.macFirefox), { client: { os: 'macOS', browser: 'Firefox' } })
  assert.deepEqual(clientField(UA.winWhale), { client: { os: 'Windows', browser: 'Whale' } })
  assert.deepEqual(clientField(UA.linuxOpera), { client: { os: 'Linux', browser: 'Opera' } })
  assert.deepEqual(clientField(UA.cros), { client: { os: 'ChromeOS', browser: 'Chrome' } })
})

test('짝 기기 client: 모르는 값은 빼고, 판 번호·모델은 넣지 않음', () => {
  assert.deepEqual(clientField(''), {})
  assert.deepEqual(clientField('curl/8.0'), {})
  assert.deepEqual(clientField('Mozilla/5.0 (PlayStation 5) AppleWebKit/605.1.15'), {})
  const s = JSON.stringify(clientField(UA.galaxySamsung, 5))
  for (const bad of ['SM-S938N', '15', '28.0', '130']) assert.ok(!s.includes(bad), bad)
})

test('짝 기기 client: 홈 화면 앱일 때만 home', () => {
  assert.deepEqual(clientField(UA.iphoneSafari, 5, true), { client: { os: 'iOS', browser: 'Safari', home: true } })
  assert.equal('home' in (clientField(UA.iphoneSafari, 5, false).client ?? {}), false)
  assert.deepEqual(clientField('', 0, true), {})
})
