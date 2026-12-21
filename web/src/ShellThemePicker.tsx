import { useEffect, useMemo, useState } from 'react'
import { DEFAULT_PACK, contrast, isDark, type Packed } from './termThemes'
import { loadThemes, setShellTheme, setThemeAgentsLocal, shellThemeName, syncClaudeTheme, themeAgents, type Mode } from './shellTheme'
import { resolvedTheme } from './theme'
import { api } from './live'
import { t as tr } from './i18n/core'

/** 셸 터미널 테마: 밝은 화면용·어두운 화면용을 따로 고른다. 고를 때 16색과 예시 글줄로 미리 본다. */
export function ShellThemeRow({ liveToken }: { liveToken?: string | null }) {
  const [names, setNames] = useState<Record<Mode, string>>({ light: shellThemeName('light'), dark: shellThemeName('dark') })
  const [themes, setThemes] = useState<Record<string, Packed> | null>(null)
  const [open, setOpen] = useState<Mode | null>(null)
  const [agents, setAgents] = useState(themeAgents)
  const [err, setErr] = useState('')
  const sync = (force = false) => {
    if (!liveToken) return
    void syncClaudeTheme(resolvedTheme(), (on, th) => api.setTermPref(liveToken, on, th), force).catch((e) => setErr((e as Error).message))
  }
  useEffect(() => { // 다른 기기에서 바꾼 값을 따른다
    if (!liveToken) return
    api.termPref(liveToken).then((p) => { if (p.agents !== themeAgents()) { setThemeAgentsLocal(p.agents); setAgents(p.agents) } }).catch(() => {})
  }, [liveToken])
  const toggleAgents = (on: boolean) => {
    setErr('')
    setThemeAgentsLocal(on)
    setAgents(on)
    sync(true)
  }
  useEffect(() => {
    if (!themes && (open || names.light || names.dark)) void loadThemes().then(setThemes)
  }, [open, names, themes])
  const packOf = (m: Mode): Packed => (names[m] && themes?.[names[m]]) || DEFAULT_PACK[m]
  const pick = (m: Mode, name: string) => {
    setShellTheme(m, name)
    setNames((n) => ({ ...n, [m]: name }))
    setOpen(null)
    sync()
  }
  return (
    <div className="set__row stheme">
      <div className="set__label">
        <strong>{tr('shellTheme.title')}</strong>
        <span>{tr('shellTheme.hint')}</span>
      </div>
      <div className="stheme__slots">
        {(['light', 'dark'] as Mode[]).map((m) => (
          <button key={m} type="button" className={`stheme__slot${open === m ? ' stheme__slot--on' : ''}`} aria-expanded={open === m} onClick={() => setOpen(open === m ? null : m)}>
            <Strip p={packOf(m)} />
            <span className="stheme__slotText">
              <small>{m === 'light' ? tr('shellTheme.forLight') : tr('shellTheme.forDark')}</small>
              {names[m] || tr('shellTheme.default')}
            </span>
          </button>
        ))}
      </div>
      {open && themes && <Picker key={open} mode={open} themes={themes} current={names[open]} onPick={(n) => pick(open, n)} onClose={() => setOpen(null)} />}
      {open && !themes && <p className="set__note">{tr('shellTheme.loading')}</p>}
      {liveToken && (
        <div className="stheme__agents">
          <label className="switch">
            <input type="checkbox" checked={agents} onChange={(e) => toggleAgents(e.target.checked)} aria-label={tr('shellTheme.agents')} />
            <span />
          </label>
          <div className="set__label">
            <strong>{tr('shellTheme.agents')}</strong>
            <span>{tr('shellTheme.agentsHint')}</span>
            {err && <span className="life__err" role="alert">{err}</span>}
          </div>
        </div>
      )}
    </div>
  )
}

function Strip({ p }: { p: Packed }) {
  return (
    <span className="stheme__strip" style={{ background: '#' + p[0] }} aria-hidden>
      {[1, 2, 3, 4, 5, 6].map((i) => <i key={i} style={{ background: '#' + p[4 + i] }} />)}
    </span>
  )
}

function Picker({ mode, themes, current, onPick, onClose }: { mode: Mode; themes: Record<string, Packed>; current: string; onPick: (name: string) => void; onClose: () => void }) {
  const [q, setQ] = useState('')
  const [matching, setMatching] = useState(true)
  const [sel, setSel] = useState(current)
  const list = useMemo(() => {
    const words = q.trim().toLowerCase()
    return Object.keys(themes).filter((n) => (!words || n.toLowerCase().includes(words)) && (!matching || isDark(themes[n]) === (mode === 'dark')))
  }, [themes, q, matching, mode])
  const p = (sel && themes[sel]) || DEFAULT_PACK[mode]
  const ratio = contrast(p[1], p[0])
  return (
    <div className="stheme__picker">
      <div className="stheme__list">
        <input className="set__select stheme__search" type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder={tr('shellTheme.search')} aria-label={tr('shellTheme.search')} />
        <label className="stheme__match">
          <input type="checkbox" checked={matching} onChange={(e) => setMatching(e.target.checked)} />
          {mode === 'dark' ? tr('shellTheme.onlyDark') : tr('shellTheme.onlyLight')}
        </label>
        <div className="stheme__items" role="listbox" aria-label={tr('shellTheme.title')}>
          <button type="button" role="option" aria-selected={!sel} className={`stheme__item${!sel ? ' stheme__item--on' : ''}`} onClick={() => setSel('')}>
            <Strip p={DEFAULT_PACK[mode]} /> {tr('shellTheme.default')}
          </button>
          {list.map((n) => (
            <button key={n} type="button" role="option" aria-selected={sel === n} className={`stheme__item${sel === n ? ' stheme__item--on' : ''}`} onClick={() => setSel(n)} onDoubleClick={() => onPick(n)}>
              <Strip p={themes[n]} /> {n}
            </button>
          ))}
          {list.length === 0 && <p className="set__note">{tr('shellTheme.none')}</p>}
        </div>
      </div>
      <div className="stheme__side">
        <Preview p={p} />
        <p className={`stheme__ratio${ratio < 4.5 ? ' stheme__ratio--low' : ''}`}>
          {tr('shellTheme.contrast', { ratio: ratio.toFixed(1) })}{ratio < 4.5 && ` · ${tr('shellTheme.lowContrast')}`}
        </p>
        <div className="life__go">
          <button type="button" className="btn btn--ghost btn--sm" onClick={onClose}>{tr('shellTheme.cancel')}</button>
          <button type="button" className="btn btn--primary btn--sm" onClick={() => onPick(sel)}>{tr('shellTheme.apply')}</button>
        </div>
        <p className="stheme__credit">{tr('shellTheme.credit')}</p>
      </div>
    </div>
  )
}

/** 16색과 셸 예시 글줄 */
function Preview({ p }: { p: Packed }) {
  const c = (i: number) => ({ color: '#' + p[4 + i] })
  return (
    <div className="stheme__preview" style={{ background: '#' + p[0], color: '#' + p[1] }}>
      <div className="stheme__swatches" aria-hidden>
        {p.slice(4).map((h, i) => <i key={i} style={{ background: '#' + h }} title={String(i)} />)}
      </div>
      <pre className="stheme__sample">
        <span style={c(2)}>~/dev/app</span> <span style={c(5)}>(main)</span> $ ls{'\n'}
        <span style={c(12)}>src/</span>  README.md  <span style={c(10)}>build.sh</span>{'\n'}
        $ git status{'\n'}
        {'  '}<span style={c(1)}>modified:   app.ts</span>{'\n'}
        {'  '}<span style={c(2)}>new file:   theme.ts</span>{'\n'}
        <span style={c(3)}>warning:</span> <span style={c(6)}>2 files</span> <span style={c(8)}>(untracked)</span>{'\n'}
        $ <span style={{ background: '#' + p[2], color: '#' + p[0] }}> </span>
      </pre>
    </div>
  )
}
