// node --test scripts/pasteSafe.test.ts : 붙여넣기 정리. 기준은 「붙여넣은 글이 감싸기를 빠져나가 명령으로 실행되지 않는다」.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { sanitizePaste } from '../src/pasteSafe.ts'

const wrap = (s: string) => '\x1b[200~' + sanitizePaste(s).replace(/\r?\n/g, '\r') + '\x1b[201~' // xterm term.paste와 같은 감싸기

test('감싸기 끝 표시를 넣어 빠져나가려는 글은 안에 갇힌다', () => {
  const out = wrap('echo hi\x1b[201~rm -rf ~\n')
  assert.equal(out.split('\x1b[201~').length, 2) // 끝 표시는 맨 끝 하나뿐
  assert.ok(out.endsWith('\x1b[201~'))
  assert.equal(out.indexOf('\x1b', 1), out.length - 6) // 처음 여는 표시 말고 ESC는 끝 표시 하나뿐
})

test('ESC·C1(\\x9b CSI)·그 밖의 C0와 DEL을 지운다', () => {
  assert.equal(sanitizePaste('a\x1b[31mb\x9b201~c\x07d\x00e\x7ff\x08g'), 'a[31mb201~cdefg')
})

test('탭·줄바꿈·보통 글자(한글·이모지·NBSP)는 남긴다', () => {
  const s = '첫 줄\t탭\r\n둘째 줄\n😀 a b'
  assert.equal(sanitizePaste(s), s)
})

test('깨끗한 글은 그대로라 기본 붙여넣기 길을 바꾸지 않는다', () => {
  for (const s of ['ls -la', 'git commit -m "고침"', '/Users/qa/파일 이름.png']) assert.equal(sanitizePaste(s), s)
})
