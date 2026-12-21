// node --test scripts/pairDone.test.ts : QR(rtc.html#pair=…)로 짝을 맺은 뒤 갈 앱 주소(1.2.0)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { appAfterPair, rtcEntry } from '../src/pairRules.ts'

test('운영·시험 worker·Mac 서버: rtc.html과 같은 폴더의 / 로, #pair와 찾기 글은 버린다', () => {
  assert.equal(appAfterPair('https://railpun.ch/rtc.html#pair=ABC&mac=xyz&name=Mac&pm=1'), 'https://railpun.ch/')
  assert.equal(appAfterPair('https://railpunch-test.example.workers.dev/rtc.html#pair=1'), 'https://railpunch-test.example.workers.dev/')
  assert.equal(appAfterPair('http://127.0.0.1:4317/rtc.html?x=1#pair=1'), 'http://127.0.0.1:4317/')
})

test('하위 경로에 놓여도 그 폴더의 앱으로', () => {
  assert.equal(appAfterPair('https://example.com/rp/rtc.html#pair=1'), 'https://example.com/rp/')
})

test('결과에 #pair가 남지 않는다(뒤로 가기·새로 고침이 다시 짝 맺기로 돌지 않게)', () => {
  assert.ok(!appAfterPair('https://railpun.ch/rtc.html#pair=ABC').includes('pair='))
})

test('QR 한 번 = 짝 하나: rtc.html과 앱(/)이 같은 짝 저장소를 쓰고, rtc.html은 짝 뒤 연결하지 않고 앱으로 간다', async () => {
  const fs = await import('node:fs')
  const rtc = fs.readFileSync(new URL('../src/rtc.ts', import.meta.url), 'utf8')
  const live = fs.readFileSync(new URL('../src/live.ts', import.meta.url), 'utf8')
  // 둘 다 rtcLink의 loadPaired(IndexedDB railpunch-rtc / device)를 쓴다. 앱이 이것을 읽어야 /가 번호를 다시 묻지 않는다
  assert.match(rtc, /import \{[^}]*\bsavePaired\b[^}]*\} from '\.\/rtcLink'/)
  assert.match(live, /import \{[^}]*\bloadPaired\b[^}]*\} from '\.\/rtcLink'/)
  // 짝을 맺은 바로 뒤 앱으로 replace하고 돌아온다(rtc.html이 build dev로 따로 연결하지 않게)
  // app은 rtc.html을 연 때의 주소로 정한 앱 주소(「먼저 홈 화면에 추가」에서 주소를 앱으로 바꾸기 전에 읽는다)
  assert.match(rtc, /const app = appAfterPair\(location\.href\)/)
  assert.match(rtc, /await pairFromHash\(h\)\s*\n(?:\s*\/\/.*\n)*\s*location\.replace\(app\)\s*\n\s*return/)
})

// 홈 화면 짝 흐름(12/10 실기): iPhone Safari에서 QR → 홈 화면에 추가 → 아이콘이 rtc.html로 열려 앱으로 가지 않던 일
const E = { pair: false, home: null, standalone: false, paired: false, mac: false } as const
test('iPhone 브라우저에서 QR: 「먼저 홈 화면에 추가」', () => {
  assert.equal(rtcEntry({ ...E, pair: true, home: 'ios-safari' }), 'gate')
  assert.equal(rtcEntry({ ...E, pair: true, home: 'ios-other' }), 'gate')
})
test('홈 화면 앱으로 rtc.html: 짝이 있으면 #pair(쓰인 번호)가 있어도 앱으로, 없으면 #pair로 맺고, #pair도 없으면 앱으로', () => {
  assert.equal(rtcEntry({ ...E, standalone: true, paired: true, pair: true }), 'app')
  assert.equal(rtcEntry({ ...E, standalone: true, paired: true }), 'app')
  assert.equal(rtcEntry({ ...E, standalone: true, pair: true }), 'pair')
  assert.equal(rtcEntry({ ...E, standalone: true }), 'app')
})
test('Mac 화면·데스크톱·Android 브라우저는 전과 같다', () => {
  assert.equal(rtcEntry({ ...E, standalone: true, mac: true }), 'test')
  assert.equal(rtcEntry({ ...E, standalone: true, mac: true, paired: true }), 'test')
  assert.equal(rtcEntry({ ...E, pair: true }), 'pair')
  assert.equal(rtcEntry({ ...E, paired: true }), 'test')
  assert.equal(rtcEntry(E), 'test')
})
