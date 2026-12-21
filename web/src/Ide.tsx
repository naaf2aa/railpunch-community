import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { ChevronDown, ChevronRight, File, FileLock2, Folder, RefreshCw, Save } from 'lucide-react'
import { RpIcon } from './RpIcon'
import { api } from './live'
import { LevelPicker } from './Level'
import { t as tr } from './i18n/core'
import { isImeEnter } from './imeSafe'

type Entry = { name: string; path: string; dir: boolean; size?: number; secret?: boolean }
type Open = { path: string; text: string; saved: string; mtime: number; note?: string }

/** 간이 IDE: 파일 트리, 보기·고치기(⌘S), 고른 코드를 이 세션의 에이전트에게 묻기. */
export function Files({ liveToken, project, canAsk, onAsk, want }: { liveToken: string; project: string; canAsk: boolean; onAsk: (text: string) => void; want?: string }) {
  const [tree, setTree] = useState<Record<string, Entry[]>>({})
  const [openDirs, setOpenDirs] = useState<Set<string>>(new Set(['']))
  const [file, setFile] = useState<Open | null>(null)
  const [sel, setSel] = useState<{ from: number; to: number; text: string } | null>(null)
  const [ask, setAsk] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const area = useRef<HTMLTextAreaElement>(null)

  const loadDir = useCallback(async (path: string) => {
    try {
      const list = await api.tree(liveToken, project, path)
      setTree((t) => ({ ...t, [path]: list ?? [] }))
    } catch (e) { setErr((e as Error).message) }
  }, [liveToken, project])
  useEffect(() => { setTree({}); setFile(null); setOpenDirs(new Set([''])); void loadDir('') }, [project, loadDir])
  // 변경 칸에서 파일 이름을 누르면 그 파일을 연다
  useEffect(() => { if (want) void openFile(want) }, [want]) // eslint-disable-line react-hooks/exhaustive-deps

  const toggle = (path: string) => {
    setOpenDirs((s) => {
      const n = new Set(s)
      if (n.has(path)) n.delete(path)
      else { n.add(path); if (!tree[path]) void loadDir(path) }
      return n
    })
  }
  const openFile = async (path: string) => {
    if (file && file.text !== file.saved && !confirm(tr('ide.youHaveUnsavedChanges'))) return
    setErr('')
    setSel(null)
    try {
      const f = await api.readFile(liveToken, project, path)
      if (f.binary) setFile({ path, text: '', saved: '', mtime: f.mtime, note: tr('ide.cantShowThisBecause') })
      else if (f.tooBig) setFile({ path, text: '', saved: '', mtime: f.mtime, note: tr('ide.filesOver1mbArent') })
      else setFile({ path, text: f.text ?? '', saved: f.text ?? '', mtime: f.mtime })
    } catch (e) {
      setErr((e as Error).message)
    }
  }
  const save = async () => {
    if (!file || file.note || file.text === file.saved) return
    setBusy(true)
    setErr('')
    try {
      const r = await api.saveFile(liveToken, project, file.path, file.text, file.mtime)
      setFile({ ...file, saved: file.text, mtime: r.mtime })
    } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  const onKey = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if ((e.metaKey || e.ctrlKey) && e.key === 's') { e.preventDefault(); void save() }
    if (e.key === 'Tab' && !e.shiftKey) { // 탭은 공백 두 칸
      e.preventDefault()
      const t = e.currentTarget, a = t.selectionStart, b = t.selectionEnd
      const v = t.value.slice(0, a) + '  ' + t.value.slice(b)
      setFile((f) => (f ? { ...f, text: v } : f))
      requestAnimationFrame(() => { t.selectionStart = t.selectionEnd = a + 2 })
    }
  }
  // 고른 줄 범위
  const onSelect = () => {
    const t = area.current
    if (!t || !file) return
    const { selectionStart: a, selectionEnd: b } = t
    if (b - a < 2) { setSel(null); return }
    const from = t.value.slice(0, a).split('\n').length
    const to = t.value.slice(0, b).split('\n').length
    setSel({ from, to, text: t.value.slice(a, b) })
  }
  const send = (what: string) => {
    if (!sel || !file) return
    const lines = sel.from === sel.to ? tr('ide.line', { from: sel.from }) : tr('ide.lines', { from: sel.from, to: sel.to })
    const ext = file.path.split('.').pop() ?? ''
    onAsk(`\`${file.path}\` ${lines}:\n\`\`\`${ext}\n${sel.text.slice(0, 6000)}\n\`\`\`\n${what}`)
    setAsk('')
    setSel(null)
  }

  const lineCount = useMemo(() => (file ? file.text.split('\n').length : 0), [file])
  const dirty = !!file && file.text !== file.saved

  const renderDir = (path: string, depth: number): React.ReactNode => (tree[path] ?? []).map((e) => (
    <li key={e.path}>
      <button className={`ft${file?.path === e.path ? ' ft--on' : ''}`} style={{ paddingLeft: 8 + depth * 14 }}
        onClick={() => (e.dir ? toggle(e.path) : void openFile(e.path))} title={e.secret ? tr('ide.fileThatMayContain') : e.path}>
        {e.dir ? (openDirs.has(e.path) ? <ChevronDown size={13} aria-hidden /> : <ChevronRight size={13} aria-hidden />) : <span className="ft__sp" />}
        {e.dir ? <Folder size={14} aria-hidden /> : e.secret ? <FileLock2 size={14} aria-hidden /> : <File size={14} aria-hidden />}
        <span className="ft__name">{e.name}</span>
      </button>
      {e.dir && openDirs.has(e.path) && <ul className="ft__list">{renderDir(e.path, depth + 1)}</ul>}
    </li>
  ))

  return (
    <div className="ide">
      <nav className="ide__tree" aria-label={tr('ide.files')}>
        <div className="ide__treebar">
          <span>{tr('ide.files')}</span>
          <button className="btn btn--ghost btn--icon btn--sm" onClick={() => { setTree({}); void loadDir(''); openDirs.forEach((d) => d && void loadDir(d)) }} aria-label={tr('ide.reload')} title={tr('ide.reload')}><RefreshCw size={14} aria-hidden /></button>
        </div>
        <ul className="ft__list">{renderDir('', 0)}</ul>
      </nav>
      <div className="ide__main">
        {err && <p className="life__err" role="alert">{err}</p>}
        {!file ? (
          <p className="ide__empty">{tr('ide.pickAFileOn')}</p>
        ) : (
          <>
            <div className="ide__bar">
              <span className="ide__path" title={file.path}>{file.path}{dirty ? ' •' : ''}</span>
              {(
                <LevelPicker liveToken={liveToken} kind="path" project={project} target={file.path}
                  onChange={(r) => { if (r.mark) alert(tr('ide.markedYouCanSee')) }}
                  askTarget={() => {
                    const dir = file.path.includes('/') ? file.path.slice(0, file.path.lastIndexOf('/')) : ''
                    return prompt(tr('ide.pathToMarkAs'), dir || file.path)
                  }} />
              )}
              {!file.note && (
                <button className="btn btn--primary btn--sm" disabled={!dirty || busy} onClick={() => void save()} title={tr('ide.saveS')}>
                  <Save size={14} aria-hidden /> {busy ? tr('ide.saving') : dirty ? tr('ide.save') : tr('ide.saved')}
                </button>
              )}
            </div>
            {file.note ? <p className="ide__empty">{file.note}</p> : (
              <div className="ide__edit">
                <pre className="ide__gutter" aria-hidden>{Array.from({ length: lineCount }, (_, i) => i + 1).join('\n')}</pre>
                <textarea
                  ref={area} className="ide__code" spellCheck={false} value={file.text}
                  aria-label={tr('ide.contents', { path: file.path })}
                  onChange={(e) => setFile({ ...file, text: e.target.value })}
                  onKeyDown={onKey} onSelect={onSelect}
                  onScroll={(e) => { const g = e.currentTarget.previousElementSibling as HTMLElement | null; if (g) g.scrollTop = e.currentTarget.scrollTop }}
                />
              </div>
            )}
            {sel && canAsk && (
              <div className="ide__ask" role="group" aria-label={tr('ide.sendSelectedCodeTo')}>
                <span className="ide__asklabel"><RpIcon name="ticket-ask" size={14} aria-hidden /> {sel.from === sel.to ? tr('ide.line', { from: sel.from }) : tr('ide.lines', { from: sel.from, to: sel.to })}{tr('ide.agent')}</span>
                <button className="btn btn--ghost btn--sm" onClick={() => send(tr('ide.pleaseExplainWhatThis'))}>{tr('ide.explain')}</button>
                <button className="btn btn--ghost btn--sm" onClick={() => send(tr('ide.pleaseFindAndFix'))}>{tr('ide.fix')}</button>
                <input value={ask} onChange={(e) => setAsk(e.target.value)} placeholder={tr('ide.askDirectly')} aria-label={tr('ide.askDirectly')}
                  onKeyDown={(e) => { if (e.key === 'Enter' && ask.trim() && !isImeEnter(e)) send(ask.trim()) }} />
              </div>
            )}
          </>
        )}
      </div>
    </div>
  )
}

/** 변경 내용: git 상태와 diff. 파일 이름을 누르면 그 파일을 연다. */
export function Changes({ liveToken, project, onOpen }: { liveToken: string; project: string; onOpen: (path: string) => void }) {
  const [d, setD] = useState<{ git: boolean; status?: string; diff?: string; truncated?: boolean } | null>(null)
  const [err, setErr] = useState('')
  const load = useCallback(async () => {
    setErr('')
    try { setD(await api.diff(liveToken, project)) } catch (e) { setErr((e as Error).message) }
  }, [liveToken, project])
  useEffect(() => { void load() }, [load])
  if (err) return <p className="life__err" role="alert">{err}</p>
  if (!d) return <p className="ide__empty">{tr('ide.loading')}</p>
  if (!d.git) return <p className="ide__empty">{tr('ide.thisProjectFolderIsnt')}</p>
  const status = (d.status ?? '').split('\n').filter(Boolean)
  return (
    <div className="chg">
      <div className="ide__bar">
        <span className="ide__path">{tr('ide.uncommittedChange', { n: status.length })}</span>
        <button className="btn btn--ghost btn--sm" onClick={() => void load()}><RefreshCw size={14} aria-hidden /> {tr('ide.reload')}</button>
      </div>
      {status.length > 0 && (
        <ul className="chg__files">
          {status.map((l) => {
            const code = l.slice(0, 2).trim(), path = l.slice(3)
            return <li key={l}><span className={`chg__code chg__code--${code === '??' ? 'new' : code.includes('D') ? 'del' : 'mod'}`}>{code === '??' ? tr('ide.new') : code.includes('D') ? tr('ide.deleted') : tr('ide.modified')}</span><button className="linkbtn" onClick={() => onOpen(path)}>{path}</button></li>
          })}
        </ul>
      )}
      <pre className="chg__diff">
        {(d.diff ?? '').split('\n').map((l, i) => (
          <span key={i} className={l.startsWith('+') && !l.startsWith('+++') ? 'd-add' : l.startsWith('-') && !l.startsWith('---') ? 'd-del' : l.startsWith('@@') ? 'd-hunk' : l.startsWith('diff --git') ? 'd-file' : ''}>{l + '\n'}</span>
        ))}
      </pre>
      {d.truncated && <p className="ide__empty">{tr('ide.theChangeIsToo')}</p>}
    </div>
  )
}
