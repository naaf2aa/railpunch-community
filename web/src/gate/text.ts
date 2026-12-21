// 본인 확인 오류 코드 → 화면 글(③ 오류 코드, DESIGN 낱말)
import { t as tr, type Key } from '../i18n/core'

const ERR: Record<string, Key> = {
  'gate-off': 'gate.errOff', 'gate-none': 'gate.errOff', 'gate-locked': 'gate.errLocked', 'gate-busy': 'gate.errBusy',
  'gate-changed': 'gate.errChanged', 'gate-target': 'gate.errTarget', 'gate-replay': 'gate.errExpired', 'gate-expired': 'gate.errExpired',
  'gate-cloned': 'gate.errCloned', 'gate-error': 'gate.errError', 'gate-ended': 'gate.errEnded', 'gate-timeout': 'gate.errTimeout', 'gate-link': 'gate.errLink',
  'gate-label-too-long': 'gate.errLabelLong',
}
export const gateErrText = (code?: string) => tr(ERR[code ?? ''] ?? 'gate.errError')
