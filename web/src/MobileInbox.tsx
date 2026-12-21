// 휴대폰(760px 이하) 전체 화면 메시지함(W32, 디자인 휴대폰 메시지함 기준).
// ② 상대 목록 → ③ 두 세션 대화. 앞으로 밀어 넣고 뒤로 돌아온다(inboxRoute, 브라우저 뒤로).
// - 카드 안에는 단추가 없다. 아래 엄지 줄이 고른 메시지(처음은 가장 오래된 안 보낸 것: 보내기 전 확인 먼저)에 걸린다
// - 상태 이름 다섯 개·펀치 구멍 색은 쓰지 않는다(D11). 낱말은 대기 묶음(D12)과 같다
// - 고정은 서버 S27(pinned). 옛 서버(pinned 없음)는 고정 단추를 숨긴다
import { Marquee } from './Marquee'
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { AlertTriangle, ChevronLeft, SendHorizontal } from 'lucide-react'
import { api, ApiError } from './live'
import type { Msg, MsgPeer } from './model'
import { MsgRow } from './Inbox'
import { inboxBack, openInbox, type InboxScreen } from './inboxRoute'
import { locale, t as tr } from './i18n/core'
import { sendErrView } from './pendGate'

const POLL = 5000
const hm = (s?: string) => (s ? new Date(s).toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit' }) : '')

/** 상대 순서: 고정 → 보내기 전 확인 → 안 읽음 → 마지막 시각 */
function order(ps: MsgPeer[]) {
  const rank = (p: MsgPeer) => (p.pinned ? 0 : p.pending > 0 ? 1 : p.unread > 0 ? 2 : 3)
  return [...ps].sort((a, b) => rank(a) - rank(b) || b.last.localeCompare(a.last))
}

export function MobileInbox({ liveToken, screen, nameOf }: { liveToken: string; screen: InboxScreen; nameOf: (id: string) => string }) {
  return (
    <div className="minbox" role="dialog" aria-modal="true" aria-label={tr('inbox.title')}>
      {screen.peer
        ? <Thread key={`${screen.session}|${screen.peer}`} liveToken={liveToken} session={screen.session} peer={screen.peer} nameOf={nameOf} />
        : <Peers key={screen.session} liveToken={liveToken} session={screen.session} nameOf={nameOf} />}
    </div>
  )
}

function Back() {
  return (
    <button type="button" className="btn btn--ghost btn--icon minbox__back" onClick={inboxBack} aria-label={tr('inbox.back')} title={tr('inbox.back')}>
      <ChevronLeft size={20} aria-hidden />
    </button>
  )
}

function Peers({ liveToken, session, nameOf }: { liveToken: string; session: string; nameOf: (id: string) => string }) {
  const [peers, setPeers] = useState<MsgPeer[] | null>(null)
  const [err, setErr] = useState('')
  useEffect(() => {
    let dead = false
    const load = () => api.messagePeers(liveToken, session).then((ps) => { if (!dead) { setPeers(order(ps ?? [])); setErr('') } }, (e) => { if (!dead) setErr((e as Error).message) })
    void load()
    const iv = window.setInterval(() => { if (document.visibilityState === 'visible') void load() }, POLL)
    return () => { dead = true; window.clearInterval(iv) }
  }, [liveToken, session])
  return (
    <>
      <header className="minbox__head mq-host">
        <Back />
        {/* W78: id는 줄지 않고 세션 제목만 말줄임, 휴대폰은 결정 18대로 제목이 넘치면 저절로 흐른다 */}
        <span className="minbox__title minbox__title--row"><span className="mono minbox__id">{session}</span><span className="minbox__name"><Marquee touchAuto>{nameOf(session)}</Marquee></span></span>
        <span className="minbox__kind">{tr('inbox.title')}</span>
      </header>
      <ul className="minbox__peers" aria-label={tr('inbox.peers')}>
        {peers && peers.length === 0 && <li className="minbox__empty">{tr('inbox.emptyPeers')}</li>}
        {(peers ?? []).map((p) => (
          <li key={p.peer}>
            <button type="button" className={`mpeer${p.unread ? ' mpeer--unread' : ''}`} onClick={() => openInbox(session, p.peer)}>
              <span className="mpeer__top">
                <span className="mono mpeer__id">{p.peer}</span>
                <span className="mpeer__name">{nameOf(p.peer)}</span>
                {p.pinned && <span className="mpeer__pin">{tr('inbox.pin')}</span>}
              </span>
              <span className="mpeer__last">{p.locked ? tr('inbox.graded') : p.lastText}</span>
              <span className="mpeer__end">
                {p.pending + p.auto > 0
                  ? <span className={`peer__pill${p.pending > 0 ? ' peer__pill--ask' : ''}`} aria-label={tr('inbox.toSendN', { n: p.pending + p.auto })}><SendHorizontal size={12} aria-hidden />{p.pending + p.auto}</span>
                  : p.unread > 0 ? <span className="peer__cnt num">{p.unread}</span>
                  : <span className="mpeer__time num">{hm(p.last)}</span>}
              </span>
            </button>
          </li>
        ))}
      </ul>
      {err && <p className="inbox__err" role="alert">{err}</p>}
    </>
  )
}

function Thread({ liveToken, session, peer, nameOf }: { liveToken: string; session: string; peer: string; nameOf: (id: string) => string }) {
  const [items, setItems] = useState<Msg[]>([]) // 새것부터(서버 순서)
  const [next, setNext] = useState('')
  const [info, setInfo] = useState<MsgPeer | null>(null)
  const [err, setErr] = useState('')
  const [pick, setPick] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [fail, setFail] = useState<{ text: string; typing: boolean } | null>(null)
  const thread = useRef<HTMLOListElement>(null)
  const stick = useRef(true)

  const load = useCallback(async () => {
    try {
      const [r, ps] = await Promise.all([api.messages(liveToken, { session, peer }), api.messagePeers(liveToken, session)])
      setItems((xs) => {
        // 「이전 메시지」로 더 받은 것은 남긴다
        const fresh = r.items ?? []
        const ids = new Set(fresh.map((m) => m.id))
        const oldest = fresh[fresh.length - 1]?.at ?? ''
        return [...fresh, ...xs.filter((m) => !ids.has(m.id) && m.at < oldest)]
      })
      setNext((n) => n || r.next || '')
      setInfo((ps ?? []).find((p) => p.peer === peer) ?? null)
      setErr('')
    } catch (e) { setErr((e as Error).message) }
  }, [liveToken, session, peer])

  useEffect(() => {
    void load()
    const iv = window.setInterval(() => { if (document.visibilityState === 'visible') void load() }, POLL)
    return () => window.clearInterval(iv)
  }, [load])
  // 들어오면 읽음
  useEffect(() => { void api.messagesRead(liveToken, session, peer).catch(() => {}) }, [liveToken, session, peer])

  const shown = useMemo(() => [...items].reverse(), [items]) // 오래된 것이 위
  // 안 보낸 것: 보내기 전 확인 먼저, 그다음 자동 전달 예정, 각각 오래된 것부터
  const open = useMemo(() => [...shown.filter((m) => m.status === 'pending'), ...shown.filter((m) => m.status === 'auto')], [shown])
  const target = open.find((m) => m.id === pick) ?? open[0] ?? null

  useLayoutEffect(() => {
    const el = thread.current
    if (el && stick.current) el.scrollTop = el.scrollHeight // 처음 열면 맨 아래(최신)
  }, [shown])

  // 거절 상자가 뜨면 엄지 줄이 높아져 대화 칸이 줄어든다. 고른 카드가 상자 뒤로 가리지 않게 보이는 곳으로(디자인 판정 W32 ①)
  useLayoutEffect(() => {
    if (fail) thread.current?.querySelector('.msg--sel')?.scrollIntoView({ block: 'nearest' })
  }, [fail])

  const older = async () => {
    if (!next) return
    try {
      const r = await api.messages(liveToken, { session, peer, before: next })
      stick.current = false
      setItems((xs) => [...xs, ...(r.items ?? [])])
      setNext(r.next ?? '')
    } catch (e) { setErr((e as Error).message) }
  }
  const act = async (a: 'send' | 'drop') => {
    if (!target) return
    setBusy(true); setFail(null)
    try {
      await api.messageAct(liveToken, target.id, a)
      setPick(null) // 다음 안 보낸 것으로
      await load()
    } catch (e) {
      // 세션 상태를 모르는 화면: waiting은 권한 창이라 단정하지 않고 중립 문구로(pendGate.ts, 검토)
      const v = e instanceof ApiError ? sendErrView(e) : { key: null, text: (e as Error).message, typing: false }
      setFail({ text: v.typing ? tr('detail.hintTyping') : v.key ? tr(v.key) : v.text, typing: v.typing })
    } finally { setBusy(false) }
  }
  const pin = async () => {
    if (!info) return
    const on = !info.pinned
    setInfo({ ...info, pinned: on })
    try { await api.messagePin(liveToken, session, peer, on) } catch (e) { setInfo({ ...info }); setErr((e as Error).message) }
  }
  const idx = target ? open.indexOf(target) + 1 : 0

  return (
    <>
      <header className="minbox__head">
        <Back />
        <span className="minbox__title minbox__title--two">
          <span className="mono" title={`${nameOf(session)} ↔ ${nameOf(peer)}`}>{session} ↔ {peer}</span>
          {info && <span className="minbox__sub num">{tr('inbox.countN', { n: info.total })}{info.pending + info.auto ? ` · ${tr('inbox.toSendN', { n: info.pending + info.auto })}` : ''}</span>}
        </span>
        {info && info.pinned !== undefined && (
          <button type="button" className={`btn btn--sm minbox__pin${info.pinned ? ' minbox__pin--on' : ''}`} aria-pressed={info.pinned} onClick={() => void pin()}>
            {info.pinned ? tr('inbox.pinned') : tr('inbox.pin')}
          </button>
        )}
      </header>
      <ol className="minbox__thread" ref={thread} onScroll={(e) => { const el = e.currentTarget; stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24 }}>
        {next && <li className="inbox__older"><button type="button" className="btn btn--ghost btn--sm" onClick={() => void older()}>{tr('inbox.older')}</button></li>}
        {shown.map((m) => <MsgRow key={m.id} liveToken={liveToken} m={m} onDone={() => void load()} bare selected={target?.id === m.id} onSelect={() => { setPick(m.id); setFail(null) }} />)}
        {shown.length === 0 && <li className="minbox__empty">{tr('inbox.noMessages')}</li>}
      </ol>
      {err && <p className="inbox__err" role="alert">{err}</p>}
      {target && (
        <div className="minbox__dock">
          {fail && (
            <p className="minbox__fail" role="alert"><AlertTriangle size={15} aria-hidden /> {fail.text}</p>
          )}
          <div className="minbox__bar">
            <span className="minbox__who num">{tr('inbox.fromWho', { i: idx, n: open.length, from: target.fromAgent ? `${target.from} ${tr('inbox.fromSubagent', { name: target.fromAgent })}` : target.from })}</span>
            <button type="button" className="btn" disabled={busy} onClick={() => void act('drop')}>{tr('inbox.drop')}</button>
            <button type="button" className={`btn${target.status === 'pending' ? ' btn--primary' : ''}`} disabled={busy} onClick={() => void act('send')}>
              {target.status === 'pending' ? tr('inbox.send') : tr('inbox.sendNow')}
            </button>
          </div>
        </div>
      )}
    </>
  )
}
