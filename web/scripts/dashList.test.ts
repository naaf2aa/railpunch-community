// node --test scripts/dashList.test.ts : 대시보드와 목록 같이 보기(1.2.0)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { CELL_CLICK, cellPick, dashLayout, foldOnEnter, hotCell, midWidth } from '../src/dashList.ts'

const base = { narrow: false, phone: false, listOff: false, autoFold: false }

test('데스크톱 대시보드: 목록을 같이 그린다(사이드바 | 목록 | 대시보드)', () => {
  assert.deepEqual(dashLayout({ ...base, view: 'dash' }), { dashList: true, boardShown: true, listGone: false })
  assert.deepEqual(dashLayout({ ...base, view: 'work' }), { dashList: false, boardShown: true, listGone: false })
  for (const view of ['shelf', 'settings'] as const) assert.equal(dashLayout({ ...base, view }).boardShown, false, view)
})

test('휴대폰 웹(760px 이하·RTC)은 그대로: 대시보드만', () => {
  assert.deepEqual(dashLayout({ ...base, narrow: true, view: 'dash' }), { dashList: false, boardShown: false, listGone: false })
  assert.deepEqual(dashLayout({ ...base, phone: true, view: 'dash' }), { dashList: false, boardShown: false, listGone: false })
})

test('rp.hideList(저장한 숨김)는 세션 화면과 대시보드가 같이 쓴다', () => {
  assert.equal(dashLayout({ ...base, listOff: true, view: 'work' }).listGone, true)
  assert.equal(dashLayout({ ...base, listOff: true, view: 'dash' }).listGone, true)
})

test('761–1100 자동 접힘: 대시보드에서만 접고 세션 화면에는 번지지 않는다(저장하지 않음)', () => {
  assert.equal(midWidth(760), false); assert.equal(midWidth(761), true); assert.equal(midWidth(1100), true); assert.equal(midWidth(1101), false)
  assert.equal(foldOnEnter('dash', 1024), true)
  assert.equal(foldOnEnter('dash', 1440), false)
  assert.equal(foldOnEnter('work', 1024), false)
  assert.equal(dashLayout({ ...base, autoFold: true, view: 'dash' }).listGone, true)
  assert.equal(dashLayout({ ...base, autoFold: true, view: 'work' }).listGone, false) // 대시보드를 닫으면 원래대로
})

test('칸 한 번 누름: 목록에서 고르고 칸에 테두리, 열지 않음. 목록에 없으면 칸만', () => {
  assert.equal(CELL_CLICK, 'select')
  assert.deepEqual(cellPick('R-01', true), { select: 'R-01', mark: 'R-01', open: false })
  assert.deepEqual(cellPick('R-02', false), { select: null, mark: 'R-02', open: false })
  assert.deepEqual(cellPick('R-01', true, 'open'), { select: 'R-01', mark: null, open: true }) // 되돌리기 값
})

test('칸 강조: 칸 hover가 먼저, 없으면 목록 줄', () => {
  assert.equal(hotCell(null, 'R-01'), 'R-01')
  assert.equal(hotCell('R-02', 'R-01'), 'R-02')
  assert.equal(hotCell(null, null), null)
})
