// node --test scripts/termLinks.test.ts : 터미널 링크 열기(W53)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { linkHint, safeLink } from '../src/termLinks.ts'

test('http·https·mailto만 연다', () => {
  assert.equal(safeLink('https://railpun.ch/a?b=1'), 'https://railpun.ch/a?b=1')
  assert.equal(safeLink('http://localhost:5179/'), 'http://localhost:5179/')
  assert.equal(safeLink('mailto:support@railpun.ch'), 'mailto:support@railpun.ch')
  assert.equal(safeLink('HTTPS://Example.com'), 'https://example.com/')
})

test('다른 스킴과 이상한 주소는 열지 않는다', () => {
  for (const u of ['javascript:alert(1)', 'JaVaScRiPt:alert(1)', 'file:///etc/passwd', 'data:text/html,x', 'vscode://x', 'about:blank', '', '   ', 'not a url', '/relative', 'https://', 'https://a.com/\u0007x'])
    assert.equal(safeLink(u), null, u)
})

test('올렸을 때 실제 주소(한글 경로는 읽기 쉽게)', () => {
  assert.equal(linkHint('https://evil.example/login'), 'https://evil.example/login')
  assert.equal(linkHint('https://ko.wikipedia.org/wiki/%ED%95%9C'), 'https://ko.wikipedia.org/wiki/한')
  assert.equal(linkHint('javascript:x'), null)
})

import { filePath, relIn } from '../src/termLinks.ts'

test('file:// 링크는 경로로만(실행하지 않음)', () => {
  assert.equal(filePath('file:///Users/qa/dev/Railpunch/web/src/App.tsx'), '/Users/qa/dev/Railpunch/web/src/App.tsx')
  assert.equal(filePath('file://localhost/tmp/a%20b.txt'), '/tmp/a b.txt')
  assert.equal(filePath('file:///Users/qa/%ED%95%9C.md'), '/Users/qa/한.md')
  assert.equal(filePath('file://evil.example/share/x.app'), null)
  assert.equal(filePath('https://a.com/x'), null)
  assert.equal(filePath('file:///a/%00b'), null)
  assert.equal(safeLink('file:///Applications/Calculator.app'), null)
})

test('프로젝트 폴더 안인지', () => {
  assert.equal(relIn('/Users/qa/dev/Railpunch', '/Users/qa/dev/Railpunch/web/src/App.tsx'), 'web/src/App.tsx')
  assert.equal(relIn('/Users/qa/dev/Railpunch/', '/Users/qa/dev/Railpunch'), '')
  assert.equal(relIn('/Users/qa/dev/Railpunch', '/Users/qa/dev/RailpunchX/a'), null)
  assert.equal(relIn('/Users/qa/dev/Railpunch', '/Users/qa/dev/Railpunch/../planner/a'), null)
  assert.equal(relIn(undefined, '/a'), null)
})

import { findPaths } from '../src/termLinks.ts'

test('글자 속 절대 경로 찾기', () => {
  const p = (s: string) => findPaths(s).map((x) => x.path)
  assert.deepEqual(p('Edit /Users/qa/dev/Railpunch/web/src/App.tsx:12:3 done.'), ['/Users/qa/dev/Railpunch/web/src/App.tsx'])
  assert.deepEqual(p('저장: "/tmp/a b/c.txt"'), ['/tmp/a'])
  assert.deepEqual(p('(/Users/qa/한글.md)'), ['/Users/qa/한글.md'])
  assert.deepEqual(p('see https://railpun.ch/a/b and /help'), [])
  assert.deepEqual(p('run /compact or a/b/c'), [])
  assert.deepEqual(p('/Applications/Calculator.app/'), ['/Applications/Calculator.app'])
  const [x] = findPaths('xx /a/b.'); assert.equal(x.start, 3); assert.equal(x.end, 7)
})
