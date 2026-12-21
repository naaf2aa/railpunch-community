// 「객실 설정」 한 장·QR 카드·대화 pair 줄(1.4.1, DESIGN 이지 「설정」·「QR 카드」, 서버 검토 계약)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
const read = (f: string) => readFileSync(new URL(`../src/${f}`, import.meta.url), 'utf8')

test('객실 설정: 톱니가 한 장을 열고, 자세한 설정은 앱 새 창(옛 앱·휴대폰은 지금 창 전체 설정)', () => {
  const app = read('App.tsx'), es = read('EasySettings.tsx'), easy = read('Easy.tsx')
  assert.match(app, /\{easySheet && <EasySettings liveToken=\{liveToken\} mac=\{liveToken !== RTC\} phone=\{narrow\}/)
  assert.match(app, /if \(easySettings && view !== 'settings'\) \{ setEasySettings\(false\); setEasySheet\(true\) \}/) // 전체 설정을 닫으면 객실 설정으로
  assert.match(es, /const more = \(\) => \{ if \(!openSettingsWindow\(\)\) onMore\(\); else onClose\(\) \}/)
  // 줄 차례: 휴대폰 연결 → 다른 Mac(여러 Mac 켜짐) → 알림 → 차장 에이전트 → 언어 → 테마
  const order = ['easySet.phone\'', 'easySet.mac\'', '<NotifyRow', '<AgentRow', 'easySet.language', '<ThemeRow />']
  const at = order.map((k) => es.indexOf(k))
  assert.ok(at.every((v, i) => v > 0 && (i === 0 || v > at[i - 1])), JSON.stringify(at))
  assert.match(es, /\{mac && liveToken && \(/) // 휴대폰·다른 Mac은 Mac 화면만
  assert.match(es, /call\(liveToken, '\/api\/easy\/prefs', \{ method: 'PATCH', body: JSON\.stringify\(\{ agent: a \}\) \}\)/)
  // 쉬운 낱말: 다루다·위성·허브·지문 낱말 키를 쓰지 않음
  assert.doesNotMatch(es, /macset\.(selfFp|workerFp|add|addTitle|workerTitle)'/)
  assert.match(easy, /cabinHeader[\s\S]*<ModeSwitch to="normal"[\s\S]*easy__gearW" onClick=\{onSettings\}/)
  const ko = JSON.parse(read('i18n/ko.json'))
  assert.equal(ko.easySet.title, '객실 설정')
  assert.equal(ko.easySet.agent, '{name}의 에이전트')
})

test('QR 카드: 번호는 화면이 직접, 마지막 pair 줄만 살아 있음, paired false→true면 「연결됐습니다」', () => {
  const card = read('EasyPairCard.tsx'), easy = read('Easy.tsx')
  assert.match(card, /api\.pairing\(liveToken, pairBase\(\), force\)/)
  assert.match(card, /firstPaired\.current === false && paired === true/)
  assert.match(card, /if \(done\) return <p className="epair__done" role="status"><CheckCircle2 size=\{14\} aria-hidden \/>\{tr\('easyPair\.done'\)\}<\/p>/)
  assert.match(easy, /if \(it\.role === 'system' && it\.code === 'pair'\) \{/)
  assert.match(easy, /stale=\{it\.seq !== p\.last \|\| it\.seq <= p\.seen\}/)
  assert.match(easy, /: <p className="easy__sys">\{tr\('easyPair\.already'\)\}<\/p>/) // 휴대폰 화면은 카드 대신 한 줄
  const rules = read('easyRules.ts')
  assert.match(rules, /export interface EasyChat \{ [^\n]*paired\?: boolean;/)
})

test('Mac 앱: 「시스템 설정에서 켜기」 메시지 notifySettings', () => {
  const swift = readFileSync(new URL('../../mac/Sources/RailpunchBar/WebWindow.swift', import.meta.url), 'utf8')
  assert.match(swift, /if body\["type"\] as\? String == "notifySettings" \{ if let u = URL\(string: "x-apple\.systempreferences:com\.apple\.Notifications-Settings\.extension"\) \{ NSWorkspace\.shared\.open\(u\) \}; return \}/)
  assert.match(read('EasySettings.tsx'), /postApp\(\{ type: 'notifySettings' \}\)/)
})
