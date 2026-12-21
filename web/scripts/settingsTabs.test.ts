// 설정 탭과 원격지 화면 탭(DESIGN)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { SECTION_TAB, SET_TABS, isWide, narrowPage, remoteTab, tabKey, tabsFor, wideTab } from '../src/settingsTabs.ts'

test('설정 탭: 휴대폰 웹은 에이전트만 숨기고 기기(이 기기 지문)는 둔다', () => {
  assert.deepEqual(tabsFor(false), [...SET_TABS])
  assert.deepEqual(tabsFor(true), ['general', 'notify', 'devices', 'privacy', 'about'])
  for (const t of Object.values(SECTION_TAB)) assert.ok((SET_TABS as readonly string[]).includes(t))
})

test('넓은 폭: 바로 갈 칸 → 기억한 탭 → 일반', () => {
  assert.equal(wideTab({ focus: 'notes', saved: 'notify', phone: false }), 'about') // 옛 주소 ?settings=notes
  assert.equal(wideTab({ focus: 'license', phone: false }), 'about')
  assert.equal(wideTab({ focus: 'macs', saved: 'notify', phone: false }), 'devices')
  assert.equal(wideTab({ focus: 'tier', phone: true }), 'general') // 그 화면에 없는 칸이면 일반
  assert.equal(wideTab({ saved: 'privacy', phone: false }), 'privacy')
  assert.equal(wideTab({ saved: 'agents', phone: true }), 'general')
  assert.equal(wideTab({ saved: 'bogus', phone: false }), 'general')
  assert.equal(wideTab({ focus: 'unknown', saved: 'privacy', phone: false }), 'privacy')
})

test('좁은 폭: 늘 첫 쪽, 바로 갈 칸이 있으면 그 탭 쪽', () => {
  assert.equal(narrowPage({ phone: true }), null)
  assert.equal(narrowPage({ focus: 'notes', phone: true }), 'about')
  assert.equal(narrowPage({ focus: 'macs', phone: false }), 'devices')
  assert.equal(narrowPage({ focus: 'sound', phone: false }), null) // 일반 칸은 첫 쪽에 있다
  assert.equal(narrowPage({ focus: 'tier', phone: true }), null)
})

test('넓은 폭은 760px 이상 Mac 화면만', () => {
  assert.equal(isWide(760, false), true)
  assert.equal(isWide(759, false), false)
  assert.equal(isWide(1200, true), false)
})

test('세로 탭 키: ↑↓ 돌기, Home·End', () => {
  const l = ['a', 'b', 'c']
  assert.equal(tabKey(l, 'c', 'ArrowDown'), 'a')
  assert.equal(tabKey(l, 'a', 'ArrowUp'), 'c')
  assert.equal(tabKey(l, 'b', 'Home'), 'a')
  assert.equal(tabKey(l, 'b', 'End'), 'c')
  assert.equal(tabKey(l, 'b', 'Enter'), null)
})

test('원격지 화면은 늘 원격지 탭, 가리키면 그 탭', () => {
  assert.equal(remoteTab(), 'remotes')
  assert.equal(remoteTab('keys'), 'keys')
  assert.equal(remoteTab('gate'), 'remotes') // ui22: 본인 확인 탭은 설정 「기기」로 옮김
  assert.equal(SECTION_TAB.gate, 'devices')
  assert.equal(wideTab({ focus: 'gate', phone: false }), 'devices')
  assert.equal(narrowPage({ focus: 'gate', phone: true }), 'devices')
  assert.equal(remoteTab('bogus'), 'remotes')
})

test('엔진룸 설정 새 창(1.4.1 객실 「자세한 설정」): 앱 openSettings → /?settingswin=1, 옛 앱·브라우저는 지금 창', async () => {
  const { openSettingsWindow, wantsSettingsWin } = await import('../src/appBridge.ts')
  const sent: unknown[] = []
  const g = globalThis as unknown as { window?: unknown; location?: unknown }
  const bridge = { postMessage: (m: unknown) => { sent.push(m) } }
  g.window = { railpunchApp: { notify: 'on' }, webkit: { messageHandlers: { railpunch: bridge } } }
  assert.equal(openSettingsWindow(), false) // 옛 앱(settingsWin 없음): 보내지 않음 → 부른 쪽이 지금 창에서
  assert.deepEqual(sent, [])
  g.window = { railpunchApp: { notify: 'on', settingsWin: true }, webkit: { messageHandlers: { railpunch: bridge } } }
  assert.equal(openSettingsWindow(), true)
  assert.deepEqual(sent, [{ type: 'openSettings' }])
  g.location = { search: '?settingswin=1' }
  assert.equal(wantsSettingsWin(), true)
  g.location = { search: '?pair=1' }
  assert.equal(wantsSettingsWin(), false)
  delete g.window; delete g.location
  // 앱: 메시지 이름·창 주소·앞으로만·닫기(window.close)·판 표시
  const swift = readFileSync(new URL('../../mac/Sources/RailpunchBar/WebWindow.swift', import.meta.url), 'utf8')
  assert.match(swift, /if body\["type"\] as\? String == "openSettings" \{ WebWindow\.shared\.showSettings\(\); return \}/)
  assert.match(swift, /static let settingsQuery = "settingswin=1"/)
  assert.match(swift, /if settingsWeb\?\.url == nil \{ settingsWeb\?\.load\(URLRequest\(url: Self\.url\(path: "\/", query: Self\.settingsQuery\)\)\) \}/)
  assert.match(swift, /if webView === settingsWeb \{ settingsWindow\?\.performClose\(nil\); return \}/)
  assert.equal(swift.match(/settingsWin: true/g)?.length, 2) // 문서 시작 값과 알림 바뀜 때 다시 넣는 값 둘 다
  const xs = JSON.parse(readFileSync(new URL('../../mac/Resources/Localizable.xcstrings', import.meta.url), 'utf8')).strings
  assert.equal(xs['설정'].localizations.en.stringUnit.value, 'Settings')
  // 웹: 설정만 그리는 창, 랜딩은 그 창에 띄우지 않음
  const app = readFileSync(new URL('../src/App.tsx', import.meta.url), 'utf8')
  assert.match(app, /if \(wantsSettingsWin\(\)\) \{\n\s+return \(\n\s+<div className="setwin">\n\s+<Settings onClose=\{\(\) => window\.close\(\)\}/)
  assert.match(app, /!wantsPair\(\) && !wantsSettingsWin\(\) && !soloSessionId\(\)/)
})
