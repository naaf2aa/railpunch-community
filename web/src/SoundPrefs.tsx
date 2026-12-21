// 설정 「효과음」(W48): 전체 켜고 끄기, 음량, 종류별 켜고 끄기와 듣기. 이 기기에만 저장한다(sounds.ts)
import { Volume2 } from 'lucide-react'
import { playSound, setSoundPrefs, SOUND_KINDS, useSoundPrefs, type SoundKind } from './sounds'
import { t } from './i18n/core'
import { mtr } from './macName'

const LABEL: Record<SoundKind, () => [string, string]> = {
  needs: () => [t('sound.needs'), t('sound.needsHint')],
  done: () => [t('sound.done'), t('sound.doneHint')],
  msg: () => [t('sound.msg'), t('sound.msgHint')],
  sent: () => [t('sound.sent'), t('sound.sentHint')],
  up: () => [t('sound.up'), t('sound.upHint')],
  down: () => [t('sound.down'), mtr('sound.downHint')],
  err: () => [t('sound.err'), t('sound.errHint')],
}

export function SoundPrefs() {
  const p = useSoundPrefs()
  return (
    <div className="snd">
      <div className="set__row">
        <div className="set__label">
          <strong id="snd-on">{t('sound.on')}</strong>
          <span>{t('sound.onHint')}</span>
        </div>
        <label className="switch">
          <input type="checkbox" aria-labelledby="snd-on" checked={p.on} onChange={(e) => setSoundPrefs({ ...p, on: e.target.checked })} />
          <span aria-hidden />
        </label>
      </div>
      <div className="set__row">
        <div className="set__label">
          <strong id="snd-vol">{t('sound.volume')}</strong>
          <span className="num">{p.vol}%</span>
        </div>
        <input className="snd__vol" type="range" min={0} max={100} step={5} value={p.vol} aria-labelledby="snd-vol" disabled={!p.on}
          onChange={(e) => setSoundPrefs({ ...p, vol: Number(e.target.value) })}
          onPointerUp={() => void playSound('done', { preview: true })} onKeyUp={() => void playSound('done', { preview: true })} />
      </div>
      {SOUND_KINDS.map((k) => {
        const [name, hint] = LABEL[k]()
        return (
          <div className="set__row" key={k}>
            <div className="set__label">
              <strong id={`snd-${k}`}>{name}</strong>
              <span>{hint}</span>
            </div>
            <div className="snd__ctl">
              <button type="button" className="btn btn--ghost btn--sm snd__play" aria-label={t('sound.play', { name })} title={t('sound.play', { name })}
                onClick={() => void playSound(k, { preview: true })}>
                <Volume2 size={15} aria-hidden />
              </button>
              <label className="switch">
                <input type="checkbox" aria-labelledby={`snd-${k}`} checked={p.kinds[k]} disabled={!p.on}
                  onChange={(e) => setSoundPrefs({ ...p, kinds: { ...p.kinds, [k]: e.target.checked } })} />
                <span aria-hidden />
              </label>
            </div>
          </div>
        )
      })}
      <p className="set__note">{t('sound.note')}</p>
    </div>
  )
}
