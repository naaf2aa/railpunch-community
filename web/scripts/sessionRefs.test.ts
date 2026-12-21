// node --test scripts/sessionRefs.test.ts : 세션 가리키기(1.4.1) 번호 찾기
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { findSessionRefs, linkableRefs } from '../src/sessionRefs.ts'

const ids = (s: string) => findSessionRefs(s).map((r) => r.id)

test('이 Mac의 번호 꼴을 찾는다', () => {
  assert.deepEqual(ids('R-20-R726 세션에서 이어가세요'), ['R-20-R726'])
  assert.deepEqual(ids('[R-20 → 메시지] 그리고 R-03, D-02-r610, 기-18'), ['R-20', 'R-03', 'D-02-r610', '기-18'])
  assert.deepEqual(ids('[R-20-R959 감사] 통과'), ['R-20-R959'])
})

test('네 자리 36진수 코드와 옛 긴 번호를 통째로 찾는다', () => {
  const refs = ['2-01-AB12', 'R-20-AB12', '기-01-0000', 'P-123-ABCD', 'R-20-1A2B', 'R-20-R664-r671']
  assert.deepEqual(ids(refs.join(' ')), refs)
  assert.deepEqual(linkableRefs('세션2-01-AB12에서', (id) => id === '2-01-AB12'), [{ id: '2-01-AB12', start: 2, end: 11 }])
  assert.deepEqual(ids('12-01-AB12 M2·2-01-AB12 2-01-AB123 2-01'), [])
  assert.deepEqual(ids('R-20-123 R-20-12AB3 R-20-1a2B M2·R-20-AB12'), [])
  assert.deepEqual(linkableRefs('세션R-20-AB12에서', (id) => id === 'R-20-AB12'), [{ id: 'R-20-AB12', start: 2, end: 11 }])
  assert.deepEqual(linkableRefs('R-20-AB12', (id) => id === 'R-20'), [])
})

test('가장 긴 꼴을 잡고, 자리 표시는 맞다', () => {
  const [r] = findSessionRefs('보기: R-20-R726.')
  assert.deepEqual(r, { id: 'R-20-R726', start: 4, end: 13 })
})

test('앞뒤가 글자·숫자·「-」면 잡지 않는다', () => {
  assert.deepEqual(ids('ABCD-20 1R-20 R-201 R-20x R-20- -R-20 R-2 a/R-20'), ['R-20'])
  assert.deepEqual(ids('MR-20-R7Z'), [])
})

test('조사가 바로 붙어도 잡는다(한글·가나·한자), 영문이 붙으면 잡지 않는다', () => {
  assert.deepEqual(ids('R-20에게 묻고 R-20-R726에서 이어서 R-25의 결과'), ['R-20', 'R-20-R726', 'R-25'])
  assert.deepEqual(ids('R-20に送る、R-03的结果'), ['R-20', 'R-03'])
  assert.deepEqual(ids('R-20-R726을 R-20-R7a'), ['R-20-R726'])
})

test('다른 Mac 세션 꼴(M2·S-17)은 1차에 잡지 않는다', () => {
  assert.deepEqual(ids('M2·S-17 과 S-17'), ['S-17'])
})

test('실제 있는 번호만(자기 번호는 has가 뺀다)', () => {
  const has = (id: string) => ['R-20-R726'].includes(id)
  assert.deepEqual(linkableRefs('R-20 R-20-R726 R-21', has).map((r) => r.id), ['R-20-R726'])
})

test('한글·가나·한자가 앞에 바로 붙어도 잡는다(머리글자를 줄여 목록 번호를 찾음), 영문·숫자가 붙으면 잡지 않는다', () => {
  const has = (id: string) => ['R-20', 'R-03', '기-18'].includes(id)
  const got = (s: string) => linkableRefs(s, has).map((r) => [r.id, r.start])
  assert.deepEqual(got('セッションR-20に送る'), [['R-20', 5]])
  assert.deepEqual(got('会话R-20的结果'), [['R-20', 2]])
  assert.deepEqual(got('세션R-03에서'), [['R-03', 2]])
  assert.deepEqual(got('보기-18 기-18'), [['기-18', 1], ['기-18', 6]])
  assert.deepEqual(got('xR-20 9R-20 -R-20 M2·R-20'), [])
})

import { stripTypeScriptTypes } from 'node:module'
import { readFileSync } from 'node:fs'
const read = (p: string) => readFileSync(new URL(`../src/${p}`, import.meta.url), 'utf8')
const LANGS = ['ko', 'en', 'es', 'fr', 'ja', 'zh-Hans', 'zh-Hant']

test('기본번호 계산과 발급 기록에서 새 파생 주소와 옛 긴 주소를 제외한다', async () => {
  // 모델의 화면 예시 데이터와 번역 의존성 없이 번호 발급 함수만 실행한다.
  const model = read('model.ts')
  const src = model.slice(model.indexOf('function baseNumber'), model.indexOf('export const realTime'))
  const { nextId, noteIssued } = await import('data:text/javascript,' + encodeURIComponent(stripTypeScriptTypes(src)))
  const p = { letter: 'R' }
  const tickets = ['R-03', 'R-20-AB12', 'R-25-R664-r671', 'P-99'].map((id) => ({ id }))
  assert.equal(nextId(tickets, p), 'R-04')
  for (const t of tickets) noteIssued(t.id)
  assert.equal(nextId([], p), 'R-04')
  noteIssued('R-100')
  assert.equal(nextId([], p), 'R-101')
})

test('문구: 새 낱말 넷은 7개 언어 모두, 「새 창으로 보기」(detail.newWindow)는 menu.openWindow로 모음', () => {
  for (const l of LANGS) {
    const j = JSON.parse(read(`i18n/${l}.json`))
    for (const k of ['showInList', 'openTab', 'archivedSession', 'pointMenu']) assert.ok(j.menu[k], `${l} menu.${k}`)
    assert.ok(j.menu.pointMenu.includes('{id}'), l)
    assert.equal(j.detail.newWindow, undefined, l)
  }
  assert.ok(!read('Detail.tsx').includes("'detail.newWindow'"))
  // ja 보관 낱말은 アーカイブ 하나로(保管済み·保管庫 없음)
  assert.ok(!/保管済み|保管庫/.test(read('i18n/ja.json')))
})

test('터미널: 세션 번호 링크는 경로 링크와 같은 모양, ⌘·Ctrl-클릭은 바로', () => {
  const term = read('Terminal.tsx')
  assert.match(term, /const sessLinks = term\.registerLinkProvider\(/)
  assert.match(term, /pointRef\.current\?\.open\(r\.id, rowAt\(e, y\), e\.metaKey \|\| e\.ctrlKey, \(\) => term\.focus\(\)\)/)
  assert.match(term, /sessLinks\.dispose\(\)/)
  const app = read('App.tsx')
  assert.match(app, /point=\{pointFor\(tk\.id\)\}/)
  // 휴대폰: 바로 이동, 「뒤로」는 원래 세션으로(뒤로 가기 칸 따로). 세션 창(solo)은 바로 이동하지 않는다
  assert.match(app, /if \(narrow && !solo\) \{ if \(t\) \{ setView\('work'\); setPointBack\(\{ from: self, to: id \}\); pick\(id\) \} else setToast\(tr\('menu\.archivedSession'\)\); return \}/)
  assert.match(app, /useBackLayer\(narrow && !!pointBack, \(\) => \{ const b = pointBack; setPointBack\(null\); if \(b\) setSelected\(b\.from\) \}\)/)
  // 세션 창(?session=): 링크는 걸고 메뉴는 「새 창으로 띄우기」만
  assert.match(app, /point=\{pointFor\(st\.id, true\)\}/)
  assert.match(app, /<\/SoloFind>\n      \{pointMenuEl\}\n    <\/>\)/) // 세션 창에도 메뉴를 그린다
  assert.match(app, /key: 'list', label: tr\('menu\.showInList'\), icon: <List size=\{15\} \/>, hidden: pointMenu\.solo,/)
  assert.match(app, /setFilter\('all'\); setProjs\(\[\]\); setTag\(null\); setMacF\(null\); setRemoteF\(null\); setHideIdle\(false\)/)
})
