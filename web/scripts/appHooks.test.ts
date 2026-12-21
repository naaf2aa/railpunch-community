// node --test scripts/appHooks.test.ts : App 함수의 이른 return(짝 화면 등) 뒤에 hook이 없어야 한다.
// 12/10 51ef0c7 회귀: chromeAsk useState가 return <PairScreen /> 뒤에 있어 휴대폰 짝 화면에서 「Rendered fewer hooks」로 하얗게 깨짐
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('App: 첫 이른 return 뒤 App 본문에 use*() hook 호출이 없다', () => {
  const lines = readFileSync(new URL('../src/App.tsx', import.meta.url), 'utf8').split('\n')
  const start = lines.findIndex((l) => /^export (default )?function App\b/.test(l))
  assert.ok(start >= 0, 'App 함수를 찾지 못함')
  const end = lines.findIndex((l, i) => i > start && l === '}')
  const first = lines.findIndex((l, i) => i > start && i < end && /^  if \(.*\) return </.test(l))
  assert.ok(first > 0, '이른 return 줄을 찾지 못함(꼴이 바뀌었으면 이 시험도 고칠 것)')
  const bad = lines.slice(first, end).map((l, i) => [first + i + 1, l] as const)
    .filter(([, l]) => /^ {2}\S.*\buse[A-Z]\w*\s*[<(]/.test(l)) // App 본문 들여쓰기(2칸) 줄의 hook 호출. useState<…>( 꼴도
  assert.deepEqual(bad, [], `이른 return 뒤 hook: ${bad.map(([n]) => n).join(', ')}`)
})
