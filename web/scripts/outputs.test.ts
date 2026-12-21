// node --test scripts/outputs.test.ts : 산출물 묶음·글자(W69)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { fileKind, groupOutputs, outputLabel, outputsOf, prLabel } from '../src/outputs.ts'

test('PR 주소를 「저장소 #번호」로', () => {
  assert.equal(prLabel('https://github.com/qa/railpunch/pull/42'), 'railpunch #42')
  assert.equal(prLabel('https://gitlab.com/g/sub/app/-/merge_requests/7'), 'app #7')
  assert.equal(prLabel('https://bitbucket.org/team/site/pull-requests/3'), 'site #3')
  assert.equal(prLabel('https://github.com/qa/railpunch/pull/new/main'), null)
  assert.equal(prLabel('not a url'), null)
})

test('종류별 글자', () => {
  assert.deepEqual(outputLabel({ kind: 'artifact', url: 'https://claude.ai/artifact/ExampleAsset0000000000' }), { label: 'ExampleA' })
  assert.deepEqual(outputLabel({ kind: 'deploy', url: 'https://shop.pages.dev/' }), { label: 'shop.pages.dev' })
  assert.deepEqual(outputLabel({ kind: 'file', path: 'out/report.html' }), { label: 'report.html', sub: 'out' })
  assert.deepEqual(outputLabel({ kind: 'file', path: 'a.pdf' }), { label: 'a.pdf', sub: undefined })
})

test('outputs가 없으면 artifacts로 대신하고, 이상한 것은 버린다', () => {
  assert.deepEqual(outputsOf({ artifacts: ['https://claude.ai/artifact/x'] }), [{ kind: 'artifact', url: 'https://claude.ai/artifact/x' }])
  const bad = outputsOf({ outputs: [
    { kind: 'file', path: '../etc/passwd' }, { kind: 'file', path: '/abs' }, { kind: 'deploy', url: 'javascript:alert(1)' },
    { kind: 'file', path: 'ok/a.png' }, { kind: 'pr', url: 'https://github.com/a/b/pull/1' },
  ] })
  assert.deepEqual(bad.map((o) => o.path ?? o.url), ['ok/a.png', 'https://github.com/a/b/pull/1'])
})

test('종류 순서로 묶고 묶음 안은 최근 것부터', () => {
  const g = groupOutputs([
    { kind: 'file', path: 'a', at: '2026-12-07T01:00:00Z' },
    { kind: 'artifact', url: 'https://x/1', at: '2026-12-07T01:00:00Z' },
    { kind: 'file', path: 'b', at: '2026-12-07T02:00:00Z' },
  ])
  assert.deepEqual(g.map((x) => x.kind), ['artifact', 'file'])
  assert.deepEqual(g[1].items.map((o) => o.path), ['b', 'a'])
})

test('title이 있으면 주 글자는 제목, 원래 글자는 sub로', () => {
  assert.deepEqual(outputLabel({ kind: 'artifact', url: 'https://claude.ai/artifact/ExampleAsset0000000000', title: 'Railpunch 디자인' }), { label: 'Railpunch 디자인', sub: 'ExampleA', keyed: true })
  assert.deepEqual(outputLabel({ kind: 'pr', url: 'https://github.com/a/shop-web/pull/42', title: '결제 고침' }), { label: '결제 고침', sub: '#42', keyed: true })
  assert.deepEqual(outputLabel({ kind: 'deploy', url: 'https://shop.pages.dev/', title: ' ' }), { label: 'shop.pages.dev' })
  assert.deepEqual(outputLabel({ kind: 'file', path: 'out/r.html', title: '보고서' }), { label: '보고서', sub: 'out/r.html', keyed: true })
})

test('파일 종류: HTML·코드·그 밖', () => {
  assert.equal(fileKind('out/index.html'), 'html')
  assert.equal(fileKind('a/B.HTM'), 'html')
  assert.equal(fileKind('src/app.tsx'), 'code')
  assert.equal(fileKind('README.md'), 'code')
  assert.equal(fileKind('run.sh'), 'code')
  assert.equal(fileKind('report.pdf'), 'other')
  assert.equal(fileKind('shot.png'), 'other')
  assert.equal(fileKind('Makefile'), 'other')
})
