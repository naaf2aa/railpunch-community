// node --test scripts/termThemes.test.ts : Ghostty 테마 파일 → xterm theme 변환
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { parseGhostty, toXterm, isDark, contrast } from '../src/termThemes.ts'

const sample = `# 주석
palette = 0=#262427
palette = 1=#ff666d
palette = 2=#b3e03a
palette = 3=#ffc739
palette = 4=#00cde8
palette = 5=#a392e8
palette = 6=#9deaf6
palette = 7=#fcfcfa
palette = 8=#545452
palette = 9=#ff7e83
palette = 10=#bee55e
palette = 11=#ffd05e
palette = 12=#1bd5eb
palette = 13=#b0a3eb
palette = 14=#acedf8
palette = 15=#FCFCFA
background = #262427
foreground = #fcfcfa
cursor-color = #aabbcc
cursor-text = #000000
selection-background = #112233
selection-foreground = #262427`

test('Ghostty 파일 → xterm theme', () => {
  const p = parseGhostty(sample)!
  assert.equal(p.length, 20)
  const t = toXterm(p)
  assert.equal(t.background, '#262427')
  assert.equal(t.foreground, '#fcfcfa')
  assert.equal(t.cursor, '#aabbcc')
  assert.equal(t.cursorAccent, '#262427')
  assert.equal(t.selectionBackground, '#112233')
  assert.equal(t.black, '#262427') // palette 0
  assert.equal(t.white, '#fcfcfa') // palette 7
  assert.equal(t.brightBlack, '#545452') // palette 8
  assert.equal(t.brightRed, '#ff7e83') // palette 9
  assert.equal(t.brightWhite, '#fcfcfa') // palette 15, 대문자도 소문자로
  assert.ok(isDark(p))
})

test('커서·선택 색이 없으면 글자색·palette 8로', () => {
  const p = parseGhostty(sample.replace(/cursor-color.*\n/, '').replace(/selection-background.*\n/, ''))!
  assert.equal(toXterm(p).cursor, '#fcfcfa')
  assert.equal(toXterm(p).selectionBackground, '#545452')
})

test('색이 빠진 테마는 버린다', () => {
  assert.equal(parseGhostty(sample.replace(/palette = 5=.*\n/, '')), null)
  assert.equal(parseGhostty(sample.replace(/^background.*$/m, '')), null)
})

test('대비', () => {
  assert.ok(Math.abs(contrast('#000000', '#ffffff') - 21) < 0.01)
  assert.ok(contrast('#777777', '#888888') < 1.5)
})
