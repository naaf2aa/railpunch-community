// node --test scripts/pairRules.test.ts : 짝 맺기 정리(1.2.0) — 번호 남은 시간, iPhone 브라우저 판정, 지문
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { CODE_MS, codeLeft, codeTimes, deviceFpOk, fpBoth, fpOfDigest, fpText, homeFirst, rtcTitle, shortCode, staleDevice, viaKind } from '../src/pairRules.ts'
import { readFileSync } from 'node:fs'

test('남은 시간: expiresAt 기준 막대 비율·「4:12」·끝남, 줄인 움직임은 10초 단위', () => {
  assert.deepEqual(codeLeft(CODE_MS, 0), { frac: 1, label: '5:00', over: false })
  const a = codeLeft(CODE_MS, 48_000)
  assert.equal(a.label, '4:12'); assert.equal(a.over, false); assert.ok(Math.abs(a.frac - 252 / 300) < 1e-9)
  assert.equal(codeLeft(CODE_MS, CODE_MS).over, true)
  assert.equal(codeLeft(CODE_MS, CODE_MS + 5000).label, '0:00')
  assert.equal(codeLeft(CODE_MS, 48_000, true).label, '4:20')
  assert.equal(codeLeft(CODE_MS, 299_500, true).label, '0:10')
  // 다른 창에서 받은 같은 번호: 1분 전에 나온 번호면 4:00부터
  assert.equal(codeLeft(1_000_000 + CODE_MS, 1_060_000).label, '4:00')
})

test('발급·끝 시각: 서버 issuedAt·expiresAt(ms), 없으면 받은 시각 + 5분', () => {
  assert.deepEqual(codeTimes({ issuedAt: 1000, expiresAt: 301_000 }, 9999), { at: 1000, exp: 301_000 })
  assert.deepEqual(codeTimes({}, 5000), { at: 5000, exp: 5000 + CODE_MS })
  assert.deepEqual(codeTimes({ issuedAt: 1000 }, 5000), { at: 1000, exp: 1000 + CODE_MS })
})

test('「다른 Mac 세션도 보기」 체크는 휴대폰(web·app)만', () => {
  assert.equal(viaKind('web'), true); assert.equal(viaKind('app'), true)
  assert.equal(viaKind('mac'), false); assert.equal(viaKind(undefined), false)
})

test('iPhone 브라우저면 먼저 홈 화면에 추가, 홈 화면 앱·Android·Mac은 아님', () => {
  const safari = 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1'
  const chrome = 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/130.0 Mobile/15E148 Safari/604.1'
  assert.equal(homeFirst(safari, false), 'ios-safari')
  assert.equal(homeFirst(chrome, false), 'ios-other')
  assert.equal(homeFirst(safari, true), null)
  assert.equal(homeFirst('Mozilla/5.0 (Linux; Android 15) Chrome/130 Mobile', false), null)
  assert.equal(homeFirst('Mozilla/5.0 (Macintosh; Intel Mac OS X 15_0) Safari/605', false), null)
})

test('지문: 모르면 「…」, 둘 다 알아야 승인', () => {
  assert.equal(fpText('abcd-ef01'), 'ABCD-EF01')
  assert.equal(fpText(''), '…'); assert.equal(fpText(undefined), '…'); assert.equal(fpText('ABCDEF01'), '…')
  assert.equal(fpBoth('ABCD-EF01', '0123-4567'), true)
  assert.equal(fpBoth('ABCD-EF01', undefined), false)
  assert.equal(shortCode('123456'), '123 456')
})

test('기기 지문 = SPKI sha256 앞 4바이트, 서버 deviceFp는 없으면 통과·다르면 멈춤', () => {
  const spki = Buffer.from('3059301306072a8648ce3d020106082a8648ce3d03010703420004', 'hex')
  const d = createHash('sha256').update(spki).digest()
  const fp = fpOfDigest(new Uint8Array(d))
  assert.equal(fp, `${d.subarray(0, 2).toString('hex')}-${d.subarray(2, 4).toString('hex')}`.toUpperCase())
  assert.equal(deviceFpOk(fp, undefined), true)
  assert.equal(deviceFpOk(fp, ''), true)
  assert.equal(deviceFpOk(fp, fp.toLowerCase()), true)
  assert.equal(deviceFpOk(fp, '0000-0000'), false)
})

test('짝 5대 제한(1.3.0): Mac끼리 짝은 빼고 승인 대기·종류 모름은 센다', async () => {
  const { pairCount, pairFull, countText, PAIR_LIMIT } = await import('../src/pairRules.ts')
  const devs = [{ kind: 'web' }, { kind: 'app' }, { kind: 'mac' }, {}, { kind: 'web' }]
  assert.equal(pairCount(devs), 4)
  assert.equal(countText(4), '4 / 5')
  assert.equal(PAIR_LIMIT, 5)
  assert.equal(pairFull(4), false)
  assert.equal(pairFull(5), true)
})

test('오래 안 쓴 짝 기기: 30일 넘게 안 붙음', () => {
  const now = Date.parse('2026-12-10T00:00:00Z')
  assert.equal(staleDevice({ kind: 'web', lastSeen: '2026-11-01T00:00:00Z' }, now), true)
  assert.equal(staleDevice({ kind: 'web', lastSeen: '2026-11-20T00:00:00Z' }, now), false)
  assert.equal(staleDevice({ kind: 'app', lastSeen: '0001-01-01T00:00:00Z', pairedAt: '2026-10-01T00:00:00Z' }, now), true)
  assert.equal(staleDevice({ kind: 'web' }, now), false)
  assert.equal(staleDevice({ kind: 'web', pending: true, pairedAt: '2026-01-01T00:00:00Z' }, now), false)
  assert.equal(staleDevice({ kind: 'mac', lastSeen: '2026-01-01T00:00:00Z' }, now), false)
  // 지금 연결된 기기는 lastSeen이 오래돼도 아니다(lastSeen은 새 연결 때만 바뀜)
  assert.equal(staleDevice({ kind: 'web', lastSeen: '2026-10-01T00:00:00Z' }, now, true), false)
  // 30일 경계: 딱 30일은 아직, 넘으면 오래 안 씀
  assert.equal(staleDevice({ kind: 'web', lastSeen: '2026-11-10T00:00:00Z' }, now), false)
  assert.equal(staleDevice({ kind: 'web', lastSeen: '2026-11-09T23:59:00Z' }, now), true)
})

test('rtc.html: 「먼저 홈 화면에 추가」 때 iOS가 읽는 머리 정보가 index.html과 같다, 문 길 제목은 앱 이름', () => {
  const read = (f: string) => readFileSync(new URL(`../${f}`, import.meta.url), 'utf8')
  const head = (html: string) => html.slice(0, html.indexOf('</head>'))
  const app = head(read('index.html'))
  const rtc = head(read('rtc.html'))
  for (const re of [/<link rel="manifest"[^>]*>/, /<link rel="apple-touch-icon"[^>]*>/, /<meta name="apple-mobile-web-app-capable"[^>]*>/, /<meta name="apple-mobile-web-app-title"[^>]*>/]) {
    const tag = app.match(re)?.[0]
    assert.ok(tag, `index.html에 ${re}`)
    assert.ok(rtc.includes(tag), `rtc.html에 ${tag}`)
  }
  assert.match(rtc, /crossorigin="use-credentials"/)
  // 아이콘 보강(12/11): 크기를 밝히고, link 없이 루트 이름을 찾는 쪽에도 SPA HTML 대신 같은 그림(brand/build.mjs가 뽑음)
  assert.match(app, /<link rel="apple-touch-icon" sizes="180x180" href="\/apple-touch-icon.png" \/>/)
  assert.deepEqual(readFileSync(new URL('../public/apple-touch-icon-precomposed.png', import.meta.url)), readFileSync(new URL('../public/apple-touch-icon.png', import.meta.url)))
  assert.equal(rtcTitle('gate', '직접 연결 시험'), 'Railpunch')
  assert.equal(rtcTitle('test', '직접 연결 시험'), 'Railpunch · 직접 연결 시험')
  assert.equal(rtcTitle('pair', 'Direct test'), 'Railpunch · Direct test')
})
