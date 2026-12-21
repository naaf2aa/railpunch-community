// Mac 화면 어디서든: 서버 키 대기(① GET /api/ssh/hostkeys pending)가 생기면 ③ 창을 띄운다(DESIGN ③).
// [그만두기]·[닫기]로 닫은 대기는 그 대기의 at까지 기억해 다시 띄우지 않는다. 같은 지문이라도 다시 접속하면 서버가 at를 새로 하므로
// 창이 다시 뜬다(실기 A1). 닫은 뒤에는 설정 원격지 줄의 「서버 키 확인 필요」로도 다시 열 수 있다.
import { useEffect, useState } from 'react'
import { remoteApi, type HostKeyPending, type Remote } from './api'
import { HostKeyDialog } from './HostKeyDialog'
import { remotesChanged } from './useRemoteOpen'
import { hkKey, hkPrune, hkRemotes, hkToShow, showBidi } from './rules'

export function HostKeyWatch({ liveToken, remotes }: { liveToken: string; remotes: Remote[] }) {
  const [pending, setPending] = useState<HostKeyPending[]>([])
  const [closed, setClosed] = useState<Map<string, string>>(new Map())
  useEffect(() => {
    let stop = false
    const load = () => remoteApi.hostKeys(liveToken).then((h) => {
      if (stop) return
      const l = h.pending ?? []
      setPending(l)
      setClosed((c) => (c.size ? hkPrune(c, l) : c))
    }, () => {})
    void load()
    const id = window.setInterval(() => { if (document.visibilityState === 'visible') void load() }, 3000)
    return () => { stop = true; clearInterval(id) }
  }, [liveToken])
  const p = hkToShow(pending, closed)
  if (!p) return null
  const { first: r, name } = hkRemotes(p, remotes)
  const dismiss = () => setClosed((c) => new Map(c).set(hkKey(p), p.at ?? ''))
  return <HostKeyDialog liveToken={liveToken} pending={p} user={r?.user} name={name && showBidi(name)} onClose={dismiss} onDone={() => { dismiss(); setPending((l) => l.filter((x) => x !== p)); remotesChanged() }} />
}
