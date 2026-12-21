// 세션 메시지함 옆 패널(W23, D5 시안 「메시지함」, 서버 S12 messages.go).
// 대시보드에서 세션을 누르면 그 세션의 상대 목록 + 고른 상대와의 대화, 선을 누르면 두 세션 사이 대화만.
// - 확인 대기(pending)는 빨간 구멍과 stamp-tint 줄, 자동 전달 대기(auto)는 대기 노랑 구멍과 warn-tint 줄, 나머지는 색 없음
// - 대화는 오래된 것이 위, 최신이 아래. 열면 맨 아래로 간다. 3줄 넘으면 접고 「펼치기 · N줄」
// - 등급 원문(locked)은 「원문 요청」을 눌러야 받고(서버는 이 Mac 화면이나 양자 내성 연결에만 준다), 패널을 닫으면 버린다
import { Marquee } from './Marquee'
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Clock, SendHorizontal, X } from 'lucide-react'
import { api, ApiError } from './live'
import type { Msg, MsgPeer } from './model'
import { Hole } from './Ticket'
import { locale, t as tr } from './i18n/core'

const CLAMP = 3
const POLL = 5000

const hm = (s?: string) => (s ? new Date(s).toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit' }) : '')
const mins = (s: string) => Math.max(0, Math.round((Date.now() - Date.parse(s)) / 60_000))

export function StatusText({ m }: { m: Msg }) {
  if (m.status === 'pending') return <span className="msg__st msg__st--pend"><Hole status="needs" />{tr('inbox.pendingFor', { n: mins(m.at) })}</span>
  // 상태 이름 다섯 개는 세션 상태에만(D11): 대기 구멍 대신 Clock 아이콘
  if (m.status === 'auto') return <span className="msg__st msg__st--auto"><Clock size={13} aria-hidden />{tr('inbox.autoWaiting')}</span>
  if (m.status === 'delivered') return <span className="msg__st">{tr('inbox.deliveredAt', { t: hm(m.deliveredAt ?? m.at) })}</span>
  if (m.status === 'dropped') return <span className="msg__st">{tr('inbox.dropped')}</span>
  return <span className="msg__st">{tr('inbox.expired')}</span>
}

// 「자동」은 흔한 쪽이라 칩을 달지 않는다. 직접 보냄·맡긴 일 결과만(디자인 판정 W23 ⑤)
const VIA: Record<string, () => string> = { manual: () => tr('inbox.viaManual'), result: () => tr('inbox.viaResult') }

/** bare: 카드 안에 버튼 없이(휴대폰 메시지함, 엄지 줄에서 조작, W32). selected·onSelect: 엄지 줄이 걸린 카드 */
export function MsgRow({ liveToken, m, onDone, bare, selected, onSelect }: { liveToken: string; m: Msg; onDone: () => void; bare?: boolean; selected?: boolean; onSelect?: () => void }) {
  const [open, setOpen] = useState(false)
  const [full, setFull] = useState<string | null>(null) // 펼쳤을 때 받은 원문(잘린 것·등급 원문). 패널을 닫으면 사라진다
  const [note, setNote] = useState('')
  const [busy, setBusy] = useState(false)
  const lines = m.lines || 1
  const long = lines > CLAMP || !!m.textCut
  const getFull = async () => {
    setNote('')
    try { setFull((await api.message(liveToken, m.id)).text); setOpen(true) } catch (e) {
      // 옛 연결(v0)에서는 등급 원문을 주지 않는다(403)
      setNote(e instanceof ApiError && e.status === 403 ? tr('inbox.viewOnMac') : (e as Error).message)
    }
  }
  const act = async (a: 'send' | 'drop') => {
    setBusy(true); setNote('')
    try { await api.messageAct(liveToken, m.id, a); onDone() } catch (e) { setNote((e as Error).message) } finally { setBusy(false) }
  }
  const cls = `msg${m.status === 'pending' ? ' msg--pend' : m.status === 'auto' ? ' msg--auto' : ''}${m.status === 'dropped' || m.status === 'expired' ? ' msg--gone' : ''}${selected ? ' msg--sel' : ''}`
  const live = m.status === 'pending' || m.status === 'auto'
  return (
    <li className={cls} onClick={bare && live && onSelect ? onSelect : undefined} aria-current={selected || undefined}>
      <div className="msg__head">
        <span className="msg__who mono">{m.from}{m.fromAgent && <span className="msg__agent">{tr('inbox.fromSubagent', { name: m.fromAgent })}</span>} → {m.to}</span>
        {m.via && VIA[m.via] && <span className="msg__via">{VIA[m.via]()}</span>}
        {m.level && <span className="msg__lv">{tr('inbox.graded')}</span>}
        <StatusText m={m} />
      </div>
      {m.status === 'auto' && m.reason === 'quiet' && <p className="msg__why">{tr('inbox.whyQuiet')}</p>/* 깨우지 않음으로 쌓임(서버 nowake.go). 사람 확인 대기(pending)로 바뀐 것은 보내기 버튼이 있으므로 까닭 줄을 내지 않는다 */}
      {m.status === 'auto' && (m.reason === 'typing' || m.reason === 'waiting') && <p className="msg__why">{m.reason === 'typing' ? tr('inbox.whyTyping', { to: m.to }) : tr('inbox.whyWaiting')}</p>}
      {m.locked && full == null
        ? <p className="msg__locked">{tr('inbox.lockedBody')} <button type="button" className="btn btn--sm" onClick={() => void getFull()}>{tr('inbox.requestOriginal')}</button></p>
        : <p className={`msg__body${open ? '' : ' msg__body--clamp'}`}>{full ?? m.text}</p>}
      {!m.locked && long && (
        <button type="button" className="btn btn--ghost btn--sm msg__fold" aria-expanded={open}
          onClick={() => { if (open) setOpen(false); else if (m.textCut && full == null) void getFull(); else setOpen(true) }}>
          {open ? tr('inbox.collapse') : tr('inbox.expandLines', { n: lines })}
        </button>
      )}
      {!bare && live && (
        <div className="msg__acts">
          {/* 주 버튼은 사람이 눌러야 가는 pending의 「보내기」만. auto는 저절로 가니 보통 버튼(⑤④) */}
          <button type="button" className={`btn btn--sm${m.status === 'pending' ? ' btn--primary' : ''}`} disabled={busy} onClick={() => void act('send')}>{m.status === 'pending' ? tr('inbox.send') : tr('inbox.sendNow')}</button>
          <button type="button" className="btn btn--sm" disabled={busy} onClick={() => void act('drop')}>{tr('inbox.drop')}</button>
        </div>
      )}
      {note && <p className="msg__warn" role="alert">{note}</p>}
    </li>
  )
}

/** 메시지함 패널. peerOnly면 두 세션 사이 대화만(선을 눌렀을 때). nameOf는 티켓 번호 → 세션 이름 */
export function Inbox({ liveToken, session, peer: peer0, peerOnly, nameOf, onOpen, onClose }: {
  liveToken: string
  session: string
  peer?: string
  peerOnly?: boolean
  nameOf: (id: string) => string
  /** 「세션 열기」: 작업 화면에서 그 세션 상세 */
  onOpen: (id: string) => void
  onClose: () => void
}) {
  const [peers, setPeers] = useState<MsgPeer[]>([])
  const [peer, setPeer] = useState<string | null>(peer0 ?? null)
  const [items, setItems] = useState<Msg[]>([]) // 새것부터(서버 순서)
  const [next, setNext] = useState('')
  const [err, setErr] = useState('')
  const thread = useRef<HTMLOListElement>(null)
  const stick = useRef(true) // 맨 아래에 붙어 있으면 새 메시지가 와도 맨 아래 유지

  useEffect(() => { setPeer(peer0 ?? null) }, [session, peer0])

  const loadPeers = useCallback(async () => {
    try {
      const ps = (await api.messagePeers(liveToken, session)) ?? []
      ps.sort((a, b) => b.last.localeCompare(a.last))
      setPeers(ps)
      setPeer((p) => p ?? ps[0]?.peer ?? null)
      setErr('')
    } catch (e) { setErr((e as Error).message) }
  }, [liveToken, session])
  const loadThread = useCallback(async () => {
    if (!peer) { setItems([]); return }
    try {
      const r = await api.messages(liveToken, { session, peer })
      setItems(r.items ?? [])
      setNext(r.next ?? '')
    } catch (e) { setErr((e as Error).message) }
  }, [liveToken, session, peer])

  useEffect(() => {
    void loadPeers(); void loadThread()
    const iv = window.setInterval(() => { if (document.visibilityState === 'visible') { void loadPeers(); void loadThread() } }, POLL)
    return () => window.clearInterval(iv)
  }, [loadPeers, loadThread])

  // 대화를 열면 읽음으로
  useEffect(() => {
    if (!peer) return
    stick.current = true
    void api.messagesRead(liveToken, session, peer).catch(() => {})
  }, [liveToken, session, peer])

  useLayoutEffect(() => {
    const el = thread.current
    if (el && stick.current) el.scrollTop = el.scrollHeight
  }, [items])

  const older = async () => {
    if (!peer || !next) return
    try {
      const r = await api.messages(liveToken, { session, peer, before: next })
      stick.current = false
      setItems((xs) => [...xs, ...(r.items ?? [])])
      setNext(r.next ?? '')
    } catch (e) { setErr((e as Error).message) }
  }
  const refresh = () => { void loadPeers(); void loadThread() }

  const cur = peers.find((p) => p.peer === peer)
  const shown = [...items].reverse() // 오래된 것이 위
  return (
    <aside className="inbox" aria-label={tr('inbox.title')}>
      {/* W78: id·단추·닫기는 줄지 않고, 세션 제목만 남은 폭을 쓴다(넘치면 말줄임, 마우스를 올린 동안 전광판) */}
      <header className="inbox__head mq-host">
        <span className="inbox__id mono">{peerOnly && peer ? `${session} ↔ ${peer}` : session}</span>
        <b className="inbox__name">{peerOnly && peer ? '' : <Marquee touchAuto>{nameOf(session)}</Marquee>}</b>
        <span className="inbox__kind">{tr('inbox.title')}</span>
        {!peerOnly && <button type="button" className="btn btn--ghost btn--sm" onClick={() => onOpen(session)}>{tr('inbox.openSession')}</button>}
        <button type="button" className="btn btn--ghost btn--icon" onClick={onClose} aria-label={tr('inbox.close')} title={tr('inbox.close')}><X size={16} aria-hidden /></button>
      </header>

      {!peerOnly && (
        <ul className="inbox__peers" aria-label={tr('inbox.peers')}>
          {peers.length === 0 && <li className="inbox__empty">{tr('inbox.noMessages')}</li>}
          {peers.map((p) => (
            <li key={p.peer}>
              <button type="button" className={`peer${p.peer === peer ? ' peer--on' : ''}${p.unread ? ' peer--unread' : ''}`} aria-pressed={p.peer === peer} onClick={() => setPeer(p.peer)}>
                <span className="peer__top">
                  <span className="peer__id mono">{p.peer}</span>
                  <span className="peer__name">{nameOf(p.peer)}</span>
                  {/* 상태 알약: 확인 대기가 있으면 확인 필요 알약, 자동 전달 대기만이면 중립 알약 + 대기 구멍(카드와 같은 색, ③) */}
                  {p.pending + p.auto > 0 ? <span className={`peer__pill${p.pending > 0 ? ' peer__pill--ask' : ''}`} title={tr('inbox.toSendN', { n: p.pending + p.auto })} aria-label={tr('inbox.toSendN', { n: p.pending + p.auto })}><SendHorizontal size={12} aria-hidden />{p.pending + p.auto}</span>
                    : p.unread > 0 ? <span className="peer__cnt num">{p.unread}</span>
                    : <span className="peer__time num">{hm(p.last)}</span>}
                </span>
                <span className="peer__last">{p.locked ? tr('inbox.graded') : p.lastText}</span>
              </button>
            </li>
          ))}
        </ul>
      )}

      {peer && (
        <>
          <p className="inbox__day">{tr('inbox.withPeer', { peer })}{cur?.readAt ? ` · ${tr('inbox.readAt', { t: hm(cur.readAt) })}` : ''}</p>
          <ol className="inbox__thread" ref={thread} onScroll={(e) => { const el = e.currentTarget; stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24 }}>
            {next && <li className="inbox__older"><button type="button" className="btn btn--ghost btn--sm" onClick={() => void older()}>{tr('inbox.older')}</button></li>}
            {shown.map((m) => <MsgRow key={m.id} liveToken={liveToken} m={m} onDone={refresh} />)}
            {shown.length === 0 && <li className="inbox__empty">{tr('inbox.noMessages')}</li>}
          </ol>
          {cur && <p className="inbox__foot num">{tr('inbox.countWith', { peer, n: cur.total })}{cur.pending + cur.auto ? ` · ${tr('inbox.toSendN', { n: cur.pending + cur.auto })}` : ''}</p>}
        </>
      )}
      {err && <p className="inbox__err" role="alert">{err}</p>}
    </aside>
  )
}
