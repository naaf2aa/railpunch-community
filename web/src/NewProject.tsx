import { useEffect, useRef, useState, type FormEvent } from 'react'
import { FolderPlus, X } from 'lucide-react'
import { addProject, getProjects, type Project } from './model'
import { api } from './live'
import { t } from './i18n/core'

type Folder = { name: string; dir: string }

/** 새 프로젝트: 이름, 폴더(새로 만들기 또는 ~/dev 아래 기존 폴더), 이런 말이 나오면 이 프로젝트로. */
export function NewProject({ liveToken, initial, onClose, onCreated }: {
  liveToken: string | null
  initial?: { name: string; keywords: string[] }
  onClose: () => void
  onCreated: (p: Project) => void
}) {
  const [name, setName] = useState(initial?.name ?? '')
  const [dir, setDir] = useState('') // '' = 새 폴더
  const [keywords, setKeywords] = useState((initial?.keywords ?? []).join(', '))
  const [folders, setFolders] = useState<Folder[]>([])
  const [root, setRoot] = useState('~/dev')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const nameRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    nameRef.current?.focus()
    if (!liveToken) return
    api.folders(liveToken).then((r) => { setFolders(r.folders); setRoot(r.root.replace(/^\/Users\/[^/]+/, '~')) }).catch(() => {})
  }, [liveToken])
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])

  // 기존 폴더를 고르면 이름이 비어 있을 때 폴더 이름을 넣어 준다.
  const pickFolder = (v: string) => {
    setDir(v)
    const f = folders.find((x) => x.dir === v)
    if (f && !name.trim()) setName(f.name)
  }

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const n = name.trim()
    if (!n) return setError(t('newProject.enterAProjectName'))
    const kw = keywords.split(/[,，]/).map((k) => k.trim()).filter(Boolean)
    setBusy(true)
    setError('')
    try {
      let p: Project
      if (liveToken) {
        p = await api.createProject(liveToken, { name: n, dir: dir || undefined, keywords: kw })
      } else {
        if (getProjects().some((x) => x.name === n)) throw new Error(t('newProject.aProjectNamedAlready', { n }))
        const taken = new Set(getProjects().map((x) => x.letter))
        const letter = [...n.toUpperCase()].find((c) => /[\p{L}\p{N}]/u.test(c) && !taken.has(c)) ?? 'X'
        p = { id: `p-${Date.now()}`, name: n, letter, keywords: kw }
      }
      addProject(p)
      onCreated(p)
    } catch (err) {
      setError((err as Error).message)
      setBusy(false)
    }
  }

  return (
    <div className="scrim" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <form className="order sheet" role="dialog" aria-modal="true" aria-labelledby="np-title" onSubmit={submit}>
        <div className="order__head">
          <h2 id="np-title">{t('newProject.newProject')}</h2>
          <button type="button" className="btn btn--ghost btn--icon" onClick={onClose} aria-label={t('newProject.close')}><X size={18} aria-hidden /></button>
        </div>
        <label className="field" htmlFor="np-name">
          <span>{t('newProject.name')}</span>
          <input id="np-name" ref={nameRef} className="input" value={name} onChange={(e) => setName(e.target.value)} placeholder={t('newProject.eGYogaStudio')} autoComplete="off" />
        </label>
        <label className="field" htmlFor="np-dir">
          <span>{t('newProject.folder')}</span>
          <select id="np-dir" value={dir} onChange={(e) => pickFolder(e.target.value)}>
            <option value="">{t('newProject.createNewFolder', { root })}/{name.trim() || t('newProject.name')})</option>
            {folders.length > 0 && (
              <optgroup label={t('newProject.foldersIn', { root })}>
                {folders.map((f) => <option key={f.dir} value={f.dir}>{f.name}</option>)}
              </optgroup>
            )}
          </select>
        </label>
        <label className="field" htmlFor="np-kw">
          <span>{t('newProject.sendToThisProject')}</span>
          <input id="np-kw" className="input" value={keywords} onChange={(e) => setKeywords(e.target.value)} placeholder={t('newProject.eGMembersBookings')} autoComplete="off" />
        </label>
        {error && <p className="sheet__error" role="alert">{error}</p>}
        <div className="order__foot">
          <span className="sheet__hint">{t('newProject.theDispatcherSendsRequests')}</span>
          <button type="submit" className="btn btn--primary" disabled={busy}>
            <FolderPlus size={17} aria-hidden /> {t('newProject.createProject')}
          </button>
        </div>
      </form>
    </div>
  )
}
