// node --test scripts/scrollPin.test.ts : 위로 올려 읽는 동안 TUI가 스크롤백을 지우고(ED3) 다시 써도 읽던 자리 찾기(12/13)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import xterm from '@xterm/xterm'
import { atBufferBottom, findPin, pinAt, pinDeadline, pinFallback, SCROLLBACK_LINES } from '../src/scrollPin.ts'

const buf = (rows: string[]) => (i: number) => rows[i]
const lines = (n: number, p = 'A') => Array.from({ length: n }, (_, i) => `${p} line ${i}`)

test('기억할 때는 보던 줄부터 세 줄의 글을 적는다(버퍼 끝을 넘으면 빈 글)', () => {
  assert.deepEqual(pinAt(buf(lines(10)), 8), { y: 8, key: ['A line 8', 'A line 9', ''] })
})

test('같은 대화가 다시 쓰이면 같은 줄 번호로 돌아간다(sure)', () => {
  const pin = pinAt(buf(lines(200)), 131)
  assert.deepEqual(findPin(buf(lines(200)), pin, 181), { y: 131, sure: true })
})

test('다시 쓴 대화 앞에 줄이 늘면 같은 글이 있는 곳으로 옮겨 간다', () => {
  const pin = pinAt(buf(lines(200)), 131)
  assert.deepEqual(findPin(buf(['h1', 'h2', 'h3', ...lines(200)]), pin, 184), { y: 134, sure: true })
  assert.deepEqual(findPin(buf(lines(200).slice(2)), pin, 179), { y: 129, sure: true })
})

test('아직 그 자리까지 다시 쓰이지 않았으면 기다린다(null)', () => {
  const pin = pinAt(buf(lines(200)), 131)
  assert.equal(findPin(buf(lines(80)), pin, 60), null)
  assert.equal(findPin(buf([]), pin, 0), null)
})

test('다시 쓰기가 마침 기억한 줄에서 끊겨 base와 같으면 기다린다(그 줄로 가면 xterm이 따라가기로 바꿈)', () => {
  const pin = pinAt(buf(lines(200)), 140)
  assert.equal(findPin(buf(lines(160)), pin, 140), null)
  assert.deepEqual(findPin(buf(lines(161)), pin, 141), { y: 140, sure: true })
})

test('같은 글이 없지만 그 줄 번호까지는 쓰였으면 그 번호로 두고 계속 찾는다(sure 아님)', () => {
  const pin = pinAt(buf(lines(200)), 131)
  assert.deepEqual(findPin(buf(lines(200, 'B')), pin, 181), { y: 131, sure: false })
})

test('보던 줄들이 모두 빈 줄이면 글로 찾지 않고 줄 번호로 끝낸다', () => {
  const rows = lines(200); rows[50] = rows[51] = rows[52] = ''
  const pin = pinAt(buf(rows), 50)
  assert.deepEqual(findPin(buf(lines(200)), pin, 181), { y: 50, sure: true })
  assert.equal(findPin(buf(lines(30)), pin, 10), null)
})

test('찾는 범위 밖의 같은 글은 쓰지 않는다', () => {
  const pin = pinAt(buf(lines(200)), 131)
  const moved = [...lines(500, 'X'), ...lines(200)] // 같은 글이 500줄 아래로 밀림
  assert.deepEqual(findPin(buf(moved), pin, 681), { y: 131, sure: false })
})

test('짧게 다시 그리면 끝에서의 거리를 보존하고, 한 줄 위도 읽는 중이다', () => {
  assert.equal(pinFallback(90, 100, 60), 50)
  assert.equal(pinFallback(10, 100, 10), 0)
  assert.equal(pinFallback(90, 100, 0), 0)
  assert.equal(pinFallback(90, 100, 120), 90)
  assert.equal(atBufferBottom({ viewportY: 59, baseY: 60 }), false)
  assert.equal(atBufferBottom({ viewportY: 60, baseY: 60 }), true)
})

test('xterm 긴 출력, 추가 출력, 대체 화면, 기록 상한과 재접속 초기화', async () => {
  const term = new xterm.Terminal({ rows: 24, cols: 80, scrollback: SCROLLBACK_LINES, allowProposedApi: true })
  const write = (s: string) => new Promise<void>((done) => term.write(s, done))
  const top = () => {
    const b = term.buffer.active
    return b.getLine(b.viewportY)?.translateToString(true)
  }
  try {
    await write(lines(8000).join('\r\n') + '\r\n')
    term.scrollToTop()
    assert.equal(top(), 'A line 0')
    term.scrollToLine(120)
    await write('new\r\n'.repeat(200))
    assert.equal(top(), 'A line 120')
    await write('\x1b[?1049h' + 'alt\r\n'.repeat(100))
    assert.equal(term.buffer.active.type, 'alternate')
    assert.equal(term.buffer.active.baseY, 0)
    await write('\x1b[?1049l')
    assert.equal(top(), 'A line 120')
    await write('new\r\n'.repeat(SCROLLBACK_LINES + term.rows - 8200))
    term.scrollToTop()
    assert.equal(term.buffer.active.baseY, SCROLLBACK_LINES)
    assert.equal(top(), 'A line 1')
    term.reset()
    await write('recent\r\n')
    assert.equal(term.buffer.active.baseY, 0)
    assert.equal(top(), 'recent')
  } finally {
    term.dispose()
  }
})

test('ED3 뒤 대체 화면에서 대기한 시간은 분할 출력 복원 시간을 줄이지 않는다', async () => {
  const term = new xterm.Terminal({ rows: 20, cols: 80, allowProposedApi: true })
  const write = (s: string) => new Promise<void>(done => term.write(s, done))
  const line = (i: number) => term.buffer.active.getLine(i)?.translateToString(true)
  let expired = false
  let cancel: (() => void) | undefined
  try {
    const data = lines(120)
    await write(data.join('\r\n'))
    term.scrollToLine(90)
    const pin = pinAt(line, term.buffer.active.viewportY)
    cancel = pinDeadline(term, () => { expired = true }, 100)
    await write('\x1b[3J\x1b[2J\x1b[H\x1b[?1049h')
    await new Promise(r => setTimeout(r, 150))
    await write('\x1b[?1049l')
    await write(data.slice(0, 30).join('\r\n'))
    assert.equal(findPin(line, pin, term.buffer.active.baseY), null)
    await write('\r\n' + data.slice(30).join('\r\n'))
    assert.equal(expired, false)
    assert.deepEqual(findPin(line, pin, term.buffer.active.baseY), { y: 90, sure: true })
    cancel()
  } finally { cancel?.(); term.dispose() }
})
