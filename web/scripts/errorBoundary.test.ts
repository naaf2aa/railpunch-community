// 뿌리 error boundary: 자식이 던지면 대체 화면(흰 화면 아님), 오류는 onError(기본 console.error)로만
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createElement } from 'react'
import { ErrorBoundary } from '../src/errorBoundary.ts'

test('자식이 던지면 대체 화면이 뜬다', () => {
  const fallback = () => '대체 화면'
  const seen: unknown[] = []
  const b = new ErrorBoundary({ fallback, onError: (e) => seen.push(e), children: createElement('p', null, '앱') })
  // 평소: 자식 그대로
  assert.equal((b.render() as { type?: string }).type, 'p')
  // 자식이 던지면 React가 getDerivedStateFromError → componentDidCatch 차례로 부른다
  const boom = new Error('렌더 예외 /Users/someone/secret')
  b.state = { ...b.state, ...ErrorBoundary.getDerivedStateFromError() }
  b.componentDidCatch(boom, { componentStack: '' })
  assert.equal(b.render(), '대체 화면')
  assert.deepEqual(seen, [boom])
})
