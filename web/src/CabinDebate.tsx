import { useEffect, useId, useRef, useState } from 'react'
import { MessagesSquare, X } from 'lucide-react'
import { ApiError, call } from './live'
import { getLang, t } from './i18n/core'
import { useBackLayer } from './backStack'
import './cabinDebate.css'

type Debate = {
  id: string
  topic: string
  status: 'idle' | 'running' | 'done' | 'stopped' | 'failed'
  messages?: { agent: 'claude' | 'codex'; text: string }[]
}
const path = '/api/easy/debate'
// 화면을 닫거나 옮겨도 전송 중인 요청만 보존한다. 응답은 다시 조회하고 저장하지 않는다.
const pending = new Map<string, Promise<void>>()

export function CabinDebate({ connection }: { connection: string }) {
  const [owner, setOwner] = useState(connection)
  const [open, setOpen] = useState(false)
  if (owner !== connection) {
    setOwner(connection)
    setOpen(false)
  }
  const trigger = useRef<HTMLButtonElement>(null)
  function close() {
    setOpen(false)
    trigger.current?.focus()
  }
  useBackLayer(open, close)
  return <>
    <button type="button" className="btn btn--ghost btn--sm debateTrigger" ref={trigger}
      aria-haspopup="dialog" aria-label={t('debate.title')} title={t('debate.title')} onClick={() => setOpen(true)}>
      <MessagesSquare size={17} aria-hidden /><span>{t('debate.title')}</span>
    </button>
    {open && <Room connection={connection} close={close} />}
  </>
}

function Room({ connection, close }: { connection: string; close: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const heading = useId()
  const [room, setRoom] = useState<Debate>()
  const [topic, setTopic] = useState('')
  const [error, setError] = useState(false)
  const [busy, setBusy] = useState(false)
  const [refresh, setRefresh] = useState(0)
  const revision = useRef(0)
  const active = room?.status === 'running'
  const ready = !!room && !busy && !error
  const count = Array.from(topic.trim()).length
  useEffect(() => {
    const el = dialog.current!
    el.showModal()
    return () => { el.close() }
  }, [])

  // 다음 조회는 앞선 응답 뒤에 예약한다. 중단하거나 연결이 바뀌면 이전 응답을 버린다.
  useEffect(() => {
    const rev = ++revision.current
    let timer: number | undefined
    async function read() {
      if (rev !== revision.current) return
      try {
        await pending.get(connection)
        if (rev !== revision.current) return
        const data = await call<Debate>(connection, path)
        if (rev !== revision.current) return
        setRoom(data)
        setError(false)
        if (data.status === 'running') timer = window.setTimeout(read, 1500)
      } catch {
        if (rev === revision.current) setError(true)
      }
    }
    void read()
    return () => { ++revision.current; window.clearTimeout(timer) }
  }, [connection, refresh])

  async function submit() {
    if (busy || !room || (!active && (!ready || !count || count > 500))) return
    const rev = ++revision.current
    setBusy(true)
    try {
      const request = call<Debate>(connection, active ? path + '/stop' : path, {
        method: 'POST', body: JSON.stringify(active ? { id: room.id } : { topic: topic.trim(), lang: getLang() }),
      })
      const settled = request.then(() => {}, () => {})
      pending.set(connection, settled)
      void settled.then(() => {
        if (pending.get(connection) === settled) pending.delete(connection)
      })
      const data = await request
      if (rev !== revision.current) return
      if (!active) setTopic('')
      setRoom(data)
      setError(false)
      if (data.status === 'running') setRefresh(n => n + 1)
    } catch (e) {
      if (rev !== revision.current) return
      if (e instanceof ApiError && e.status === 409) setRefresh(n => n + 1)
      else setError(true)
    } finally {
      if (rev === revision.current) setBusy(false)
    }
  }

  return <dialog className="debateRoom" ref={dialog} aria-labelledby={heading}
    onCancel={e => { e.preventDefault(); close() }}>
    <header>
      <h2 id={heading}>{t('debate.title')}</h2>
      <button className="btn btn--ghost btn--icon" type="button" aria-label={t('easy.newBlocked.close')} onClick={close}><X size={18} aria-hidden /></button>
    </header>
    <div className="debateBody">
      {room && room.status !== 'idle' && <>
        <h3>{room.topic}</h3>
        <div role="log" aria-label={t('debate.title')}>
          {room.messages?.map(({ agent, text }, i) => <article key={room.id + i} data-agent={agent}>
            <strong>{agent === 'claude' ? 'Claude' : 'Codex'}</strong>
            <p>{text}</p>
          </article>)}
        </div>
        <p role="status">{t(`debate.${room.status}`)}</p>
      </>}
      {error && <div role="alert">{t('debate.error')} <button type="button" className="btn" disabled={busy}
        onClick={() => setRefresh(n => n + 1)}>{t('cabinShelf.retry')}</button></div>}
      {room && !active && <label>{t('debate.topic')}
        <textarea rows={3} value={topic} disabled={busy} onChange={e => setTopic(e.target.value)} />
        <small>{count} / 500</small>
      </label>}
      {!active && <p>{t('debate.notice')}</p>}
    </div>
    <footer>
      <button className="btn btn--primary" type="button" disabled={busy || (!active && (!ready || !count || count > 500))}
        onClick={() => void submit()}>{t(active ? 'debate.stop' : 'debate.start')}</button>
    </footer>
  </dialog>
}
