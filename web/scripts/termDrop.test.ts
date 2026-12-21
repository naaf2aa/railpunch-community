// node --test scripts/termDrop.test.ts : 터미널 파일 붙이기·놓기(W41 ③, W42)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { folderPath, newGroup, overGroupLimit, pathLine, pickFiles, pool, quotePath } from '../src/termDrop.ts'

const f = (name: string, type: string) => ({ name, type })

test('여러 파일을 한꺼번에: 따옴표 경로를 공백으로 이은 한 줄(Enter 없음)', () => {
  assert.equal(pathLine(['/Users/qa/Railpunch/첨부/2026-12/up-1-a.png', '/Users/qa/Railpunch/첨부/2026-12/up-2-b c.go']),
    "'/Users/qa/Railpunch/첨부/2026-12/up-1-a.png' '/Users/qa/Railpunch/첨부/2026-12/up-2-b c.go' ")
  assert.ok(!/[\r\n]/.test(pathLine(['/a.png', '/b.png'])))
  assert.equal(pathLine([]), '')
})

test('경로 안의 작은따옴표는 셸에 안전하게, ~/는 따옴표 밖', () => {
  assert.equal(quotePath("/x/it's.png"), "'/x/it'\\''s.png'")
  assert.equal(quotePath('~/Railpunch/첨부/2026-12/g1/proj'), "~/'Railpunch/첨부/2026-12/g1/proj'")
})

test('붙여넣기·끌어 놓기 모두 여러 파일(종류 제한 없음), 단독 스크린샷만 첨부', () => {
  const finder = [f('shot one.png', 'image/png'), f('b.jpg', 'image/jpeg'), f('notes.pdf', 'application/pdf')]
  for (const kind of ['paste', 'drop'] as const) assert.deepEqual(pickFiles(finder, kind).map((x) => x.name), ['shot one.png', 'b.jpg', 'notes.pdf'])
  const shot = f('image.png', 'image/png')
  const tiff = f('image.tiff', 'image/tiff')
  assert.deepEqual(pickFiles([shot], 'paste'), [shot])
  assert.deepEqual(pickFiles([tiff, shot], 'paste'), [shot])
  assert.deepEqual(pickFiles([tiff], 'paste'), [tiff])
  assert.deepEqual(pickFiles([...finder, shot], 'paste'), finder)
  assert.equal(pickFiles([f('image.png', 'image/png')], 'drop').length, 1) // 끌어 놓은 파일 이름이 image.png여도 진짜 파일
})

test('폴더를 놓으면 입력 줄에는 폴더 자리 하나씩(여러 폴더면 공백으로 한 줄)', () => {
  const gp = '/Users/qa/Railpunch/첨부/2026-12/abc-1'
  assert.equal(pathLine([folderPath(gp, 'proj'), folderPath(gp + '/', 'my docs')]), `'${gp}/proj' '${gp}/my docs' `)
})

test('묶음 한도(200개·100MB)와 묶음 id(놓을 때마다 새것, 서버 규칙)', () => {
  assert.equal(overGroupLimit(new Array(200).fill(1)), false)
  assert.equal(overGroupLimit(new Array(201).fill(1)), true)
  assert.equal(overGroupLimit([60 << 20, 41 << 20]), true)
  const a = newGroup(), b = newGroup()
  assert.match(a, /^[A-Za-z0-9-]{1,40}$/)
  assert.notEqual(a, b)
})

test('n개씩 동시에 올려도 결과 순서는 그대로', async () => {
  let live = 0, peak = 0
  const r = await pool([1, 2, 3, 4, 5, 6, 7], 3, async (x) => { live++; peak = Math.max(peak, live); await new Promise((ok) => setTimeout(ok, 5 * (8 - x))); live--; return x * 10 })
  assert.deepEqual(r, [10, 20, 30, 40, 50, 60, 70])
  assert.ok(peak <= 3)
})
