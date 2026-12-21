// 앱 뿌리 error boundary(1.3.0, R-09 12/10): 어느 칸이든 렌더 예외 하나가 앱 전체를 하얗게 만들지 않게.
// 대체 화면은 fallback으로 받는다(글은 boot.tsx의 Crash). 오류 내용은 console.error로만 남기고 화면에는 내지 않는다(토큰·경로가 섞일 수 있음).
// JSX 없이 .ts로 둬 node 시험(scripts/errorBoundary.test.ts)이 바로 불러 쓴다.
import { Component, type ErrorInfo, type ReactNode } from 'react'

type Props = { children?: ReactNode; fallback: () => ReactNode; onError?: (error: unknown, info: ErrorInfo) => void }

export class ErrorBoundary extends Component<Props, { failed: boolean }> {
  state = { failed: false }
  static getDerivedStateFromError(): { failed: boolean } { return { failed: true } }
  componentDidCatch(error: unknown, info: ErrorInfo) {
    if (this.props.onError) this.props.onError(error, info)
    else console.error('Railpunch render error', error, info.componentStack)
  }
  render() { return this.state.failed ? this.props.fallback() : this.props.children }
}
