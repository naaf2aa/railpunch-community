import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { cellsOf, dirSub, dirsHidden, midClip, shortHome } from '../src/projectDirRules.ts'

test('허용한 폴더: 홈은 home이거나 home/로 시작할 때만 ~로(R-20-R954)', () => {
  assert.equal(shortHome('/Users/qa/dev/x', '/Users/qa'), '~/dev/x')
  assert.equal(shortHome('/Users/qa', '/Users/qa'), '~')
  assert.equal(shortHome('/Users/qax/dev', '/Users/qa'), '/Users/qax/dev') // 이름이 이어진 다른 폴더는 줄이지 않음
  assert.equal(shortHome('/Users/qa/dev', '/Users/qa/'), '~/dev')
  assert.equal(shortHome('/Users/qa/dev', undefined), '/Users/qa/dev') // via·옛 서버: 전체 경로
  assert.equal(shortHome('/opt/x', '/'), '/opt/x')
})

test('허용한 폴더: 가운데 말줄임은 마지막 폴더 이름을 남기고, 말줄임과 꼬리 사이에 틈이 없다', () => {
  const long = '/Volumes/Work/clients/acme/projects/2026/really-long-folder-name/assets'
  assert.equal(midClip('~/dev/x', 46), '~/dev/x')
  const c = midClip(long, 30)
  assert.equal([...c].length, 30)
  assert.ok(c.startsWith('/Volumes') && c.endsWith('…/assets'))
  const n = midClip('/a/' + 'x'.repeat(60), 20) // 이름이 칸보다 길면 앞 40%·뒤 60%
  assert.equal([...n].length, 20)
  assert.ok(n.includes('…'))
  assert.equal(midClip(long, 0), long) // 재기 전
})

test('허용한 폴더: 한글·가나·한자는 두 칸으로 세어 잘라도 폭을 넘지 않고 마지막 폴더 이름이 남는다(R-959)', () => {
  const cells = (s: string) => [...s].reduce((n, c) => n + cellsOf(c), 0)
  const ko = '~/문서/프로젝트/샘플샵 홈페이지/고객 상담 기록 정리/시안'
  for (const max of [12, 20, 30]) {
    const c = midClip(ko, max)
    assert.ok(cells(c) <= max, `${max}: ${c}`)
    assert.ok(c.includes('…'))
  }
  assert.ok(midClip(ko, 20).endsWith('…/시안'))
  assert.equal(cellsOf('한'), 2)
  assert.equal(cellsOf('フ'), 2)
  assert.equal(cellsOf('a'), 1)
  assert.equal(midClip('~/문서', 6), '~/문서') // 2+2+2=6칸, 자르지 않음
})

test('허용한 폴더: 둘째 줄 「날짜 · 어디서 · 폴더 없음」(기기 이름은 넣지 않음, blocked는 따로 보이지 않음 — iOS와 같음)', () => {
  const L = { date: () => '12월 11일', mac: 'Mac 화면에서', phone: '휴대폰에서', missing: '폴더 없음' }
  assert.equal(dirSub({ path: '/a', addedAt: 'x', addedFrom: 'mac' }, L), '12월 11일 · Mac 화면에서')
  assert.equal(dirSub({ path: '/a', addedAt: 'x', addedFrom: 'phone', device: '내 아이폰' }, L), '12월 11일 · 휴대폰에서')
  assert.equal(dirSub({ path: '/a', addedAt: 'x', addedFrom: 'mac', missing: true }, L), '12월 11일 · Mac 화면에서 · 폴더 없음')
  assert.equal(dirSub({ path: '/a', addedAt: 'x', addedFrom: 'mac', blocked: 'secret' }, L), '12월 11일 · Mac 화면에서')
  assert.equal(dirSub({ path: '/a', addedAt: 'x', addedFrom: 'mac' }, { ...L, date: () => '' }), 'Mac 화면에서')
})

test('허용한 폴더: via 403·옛 서버 404·405면 칸을 숨기고, 그 밖의 오류는 보인다', () => {
  for (const s of [403, 404, 405]) assert.equal(dirsHidden(s), true)
  for (const s of [500, 401, 0, undefined]) assert.equal(dirsHidden(s), false)
})

test('허용한 폴더 화면: 본인 확인 칸 바로 아래, 확인 창 없이 지우기, 토스트 「프로젝트 설정」 단추', () => {
  const style = readFileSync(new URL('../src/ProjectStyle.tsx', import.meta.url), 'utf8')
  const dirs = readFileSync(new URL('../src/ProjectDirs.tsx', import.meta.url), 'utf8')
  const app = readFileSync(new URL('../src/App.tsx', import.meta.url), 'utf8')
  const disp = readFileSync(new URL('../src/useDispatcher.ts', import.meta.url), 'utf8')
  assert.ok(style.indexOf("t('gate.phoneGate')") < style.indexOf('<ProjectDirs '), '본인 확인 칸 아래')
  assert.ok(!/confirm\(/.test(dirs), '확인 창 없음')
  assert.match(dirs, /projectDirs\.removed/)
  assert.match(disp, /tr\('perm\.remembered', \{ project: name \}\), t\.projectId \? \{ label: tr\('perm\.openProjectSettings'\), project: t\.projectId \}/)
  assert.match(app, /actNow\.label/)
  assert.match(app, /setStyleFocus\(\(n\) => \(n \?\? 0\) \+ 1\); setStyleProj\(actNow\.project\)/)
})
