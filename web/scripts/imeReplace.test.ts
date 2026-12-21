// Synthetic Korean input events.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import { ReplaceTracker } from '../src/imeReplace.ts'

type Ev = { kind: 'before' | 'input'; inputType: string; data: string | null; value: string } | { kind: 'data'; d: string }
function parse(file: string): Ev[] {
  const evs: Ev[] = []
  for (const l of fs.readFileSync(new URL(`./fixtures/${file}`, import.meta.url), 'utf8').split('\n')) {
    let m = l.match(/^\s*[\d.]+ (beforeinput|input)\s+inputType=(\S+) data=(null|".*?") isComposing=\w+ value=(".*")$/)
    if (m) { evs.push({ kind: m[1] === 'input' ? 'input' : 'before', inputType: m[2], data: JSON.parse(m[3]), value: JSON.parse(m[4]) }); continue }
    m = l.match(/^\s*[\d.]+\s+onData (".*")$/)
    if (m) evs.push({ kind: 'data', d: JSON.parse(m[1]) })
  }
  return evs
}

/** 기록을 재생해 셸로 나간 조각들. fixed=false면 고치기 전(xterm만) */
function replay(evs: Ev[], fixed: boolean): string[] {
  const t = new ReplaceTracker(), out: string[] = []
  let before = ''
  for (const e of evs) {
    if (e.kind === 'data') { t.sent(e.d); out.push(e.d); continue }
    if (e.kind === 'before') { if (e.inputType === 'insertReplacementText') before = e.value; continue }
    if (e.inputType === 'insertText' && e.data) t.inserted(e.data)
    if (e.inputType === 'insertReplacementText' && fixed) { const o = t.replaced(before, e.value); if (o) out.push(o) }
  }
  return out
}
/** 셸 입력 줄 흉내(UTF-8 로캘): \r은 새 줄, \x7f는 한 글자 지우기 */
function line(chunks: string[]): string {
  let s = ''
  for (const c of chunks.join('')) s = c === '\r' ? '' : c === '\x7f' ? Array.from(s).slice(0, -1).join('') : s + c
  return s
}
const EXPECT = ['ㅇ', '\x7f아', '\x7f안', 'ㄴ', '\x7f녀', '\x7f녕', 'ㅎ', '\x7f하', '\x7f핫', '\x7f하', '세', '\x7f셍', '\x7f세', '요', '.']

for (const file of ['keylog-1.1.2-ko.txt', 'keylog-1.1.2-ko-slow.txt']) {
  const evs = parse(file)
  test(`${file}: 바꿔치기·insertText·onData 줄을 읽었다(조합 이벤트 없음)`, () => {
    assert.ok(evs.some((e) => e.kind === 'input' && e.inputType === 'insertReplacementText'))
    assert.ok(evs.some((e) => e.kind === 'data'))
  })
  test(`${file}: 고치기 전은 사용자 보고와 같은 「ㅇㄴㅎ세요.」`, () => {
    assert.equal(line(replay(evs, false)), 'ㅇㄴㅎ세요.')
  })
  test(`${file}: 고친 뒤 「안녕하세요.」, 보낸 조각이 기대와 같다`, () => {
    const out = replay(evs, true)
    assert.deepEqual(out.filter((c) => c !== '\r'), EXPECT)
    assert.equal(line(out), '안녕하세요.')
  })
}

test('같은 글자로 바꿔치기(안→안)는 아무것도 안 보낸다', () => {
  const t = new ReplaceTracker()
  t.inserted('ㅇ'); t.sent('ㅇ')
  assert.equal(t.replaced('ㅇ', '안'), '\x7f안')
  assert.equal(t.replaced('안', '안'), '')
})

test('커서가 움직인 뒤(←·Ctrl·Enter·붙여넣기)에는 셸의 글자를 지우지 않는다', () => {
  for (const moved of ['\x1b[D', '\x03', '\r', 'pasted text']) {
    const t = new ReplaceTracker()
    t.inserted('ㅇ'); t.sent('ㅇ')
    t.sent(moved)
    assert.equal(t.replaced('ㅇ', '아'), '아', `${JSON.stringify(moved)} 뒤`)
  }
})

test('우리가 보내지 않은 글자(입력칸에만 있던 것)는 지우지 않는다', () => {
  const t = new ReplaceTracker()
  assert.equal(t.replaced('ㅇ', '아'), '아')
  assert.equal(t.replaced('아', '안'), '\x7f안', '그다음부터는 우리가 보낸 글자라 지운다')
})

test('받침이 넘어가는 경우(핫→하, 다음 음절 세)', () => {
  const t = new ReplaceTracker()
  t.inserted('ㅎ'); t.sent('ㅎ')
  const out = [t.replaced('ㅎ', '하'), t.replaced('하', '핫'), t.replaced('핫', '하')]
  t.inserted('세'); t.sent('세'); out.push('세')
  assert.equal(line(['ㅎ', ...out]), '하세')
})
