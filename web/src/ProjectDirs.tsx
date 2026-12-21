// 프로젝트 설정 「허용한 폴더」 칸(12/12 ③ diff I, DESIGN 「프로젝트 설정 「허용한 폴더」 칸」, iOS PermCard.swift ProjectDirsSection과 같은 문구).
// 머리 + 설명 + 선 목록(Folder 14 ink-2 · 경로 mono 13 ink 가운데 말줄임 · 둘째 줄 12 ink-2 · [지우기] 보조 작게). [지우기]는 확인 창 없이 바로.
// 허브를 거친 요청(via) 403·옛 서버면 칸을 그리지 않는다. 판정·글은 projectDirRules.ts(순수 함수).
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type RefObject } from 'react'
import { Folder } from 'lucide-react'
import { api, ApiError } from './live'
import { locale, t } from './i18n/core'
import { dirSub, dirsHidden, midClip, shortHome, type ProjectDir } from './projectDirRules'

export function ProjectDirs({ projectId, liveToken, home, onNotice, boxRef }: {
  projectId: string; liveToken: string
  /** 서버 /api/me의 home(있을 때만 ~로 줄임) */
  home?: string
  onNotice?: (msg: string) => void
  /** 토스트 「프로젝트 설정」으로 열 때 이 칸으로 */
  boxRef?: RefObject<HTMLDivElement | null>
}) {
  const [dirs, setDirs] = useState<ProjectDir[] | null>(null)
  const [hidden, setHidden] = useState(false)
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState('')
  // 가운데 말줄임 칸 수: 경로 칸 폭 ÷ 고정폭 글자 하나 폭(CSS 말줄임은 칸 경계에서 틈을 남겨 쓰지 않는다, 검토)
  const listRef = useRef<HTMLUListElement | null>(null)
  const probeRef = useRef<HTMLSpanElement | null>(null)
  const [cols, setCols] = useState(0)
  const hasRows = !!dirs && dirs.length > 0
  useLayoutEffect(() => {
    const ul = listRef.current, probe = probeRef.current
    if (!ul || !probe) return
    const measure = () => {
      const box = ul.querySelector<HTMLElement>('.pdirs__path')
      const ch = probe.getBoundingClientRect().width / 10
      if (box && ch > 0) setCols(Math.max(4, Math.floor(box.clientWidth / ch)))
    }
    measure()
    void document.fonts?.ready.then(measure) // 웹 글꼴(Geist Mono)이 나중에 오면 다시 잰다
    const ro = new ResizeObserver(measure)
    ro.observe(ul)
    return () => ro.disconnect()
  }, [hasRows])
  const load = useCallback(() => api.projectDirs(liveToken, projectId).then((o) => { setDirs(o.dirs ?? []); setErr('') }, (e: unknown) => {
    if (e instanceof ApiError && dirsHidden(e.status)) setHidden(true)
    else setErr(t('projectDirs.loadFail'))
  }), [liveToken, projectId])
  useEffect(() => { void load() }, [load])
  if (hidden) return null

  const date = (iso: string) => { const d = new Date(iso); return isNaN(d.getTime()) ? '' : d.toLocaleDateString(locale(), { month: 'short', day: 'numeric' }) }
  const L = { date, mac: t('projectDirs.fromMac'), phone: t('projectDirs.fromPhone'), missing: t('projectDirs.missing') }
  const remove = async (path: string) => {
    if (busy) return
    setBusy(path)
    try {
      await api.projectDirRemove(liveToken, projectId, path)
      onNotice?.(t('projectDirs.removed'))
    } catch (e) {
      // 이미 빠진 폴더(dir-not-found)는 목록만 새로 고친다
      if (!(e instanceof ApiError && e.reason === 'dir-not-found')) onNotice?.((e as Error).message)
    } finally {
      setBusy('')
      void load()
    }
  }

  return (
    <div className="pdirs" ref={boxRef} role="group" aria-labelledby="pdirs-head">
      <p className="pdirs__head" id="pdirs-head">{t('projectDirs.title')}</p>
      <p className="pdirs__hint">{t('projectDirs.hint')}</p>
      {err && <p className="pdirs__hint" role="alert">{err}</p>}
      <span className="pdirs__probe" ref={probeRef} aria-hidden>0000000000</span>
      {dirs && dirs.length === 0 && <p className="pdirs__empty">{t('projectDirs.empty')}</p>}
      {dirs && dirs.length > 0 && (
        <ul className="pdirs__list" ref={listRef}>
          {dirs.map((d) => {
            const shown = shortHome(d.path, home)
            return (
              <li key={d.path} className="pdirs__item">
                <Folder size={14} className="pdirs__ico" aria-hidden />
                <span className="pdirs__text">
                  <span className="pdirs__path" title={shown}>{cols ? midClip(shown, cols) : shown}</span>
                  <span className="pdirs__sub">{dirSub(d, L)}</span>
                </span>
                <button type="button" className="btn btn--sm" disabled={!!busy} aria-label={t('projectDirs.removeAria', { path: shown })}
                  onClick={() => void remove(d.path)}>{t('projectDirs.remove')}</button>
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}
