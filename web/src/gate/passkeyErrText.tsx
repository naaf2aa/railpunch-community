// 패스키 실패 글(DESIGN ④, 실기 C1): SecurityError(rpId가 지금 주소와 다름)면 그 주소를 Geist Mono로 보이고, 이미 있음·지원 안 함은 따로(후보 4), 나머지는 다시 누르기.
// 주소 값 뒤에 바뀌는 글이 붙지 않게 문장을 주소 앞뒤 둘로 나눠 넣는다
import type { ReactNode } from 'react'
import { t as tr, type Key } from '../i18n/core'
import { passkeyErrKind } from './passkeyErr.ts'

export function passkeyErrNode(e: unknown, o: { where: 'sheet' | 'enroll'; rpId?: string; pin?: boolean }): ReactNode {
  const kind = passkeyErrKind(e)
  // 이미 있음은 등록 때만(시트의 credentials.get도 「요청이 이미 걸려 있음」 등으로 InvalidStateError를 낼 수 있어 그때는 다시 누르기, 감사 nit)
  if (kind === 'dup' && o.where === 'enroll') return tr('gate.passkeyDup') // 다시 눌러도 같다: 옛 패스키를 Mac 화면에서 지우라는 안내
  if (kind === 'cancel' && o.where === 'enroll') return '' // 등록 중 OS 창을 닫음: 사용자가 고른 일이라 오류를 띄우지 않고 「패스키 만들기」 버튼만 남긴다(w10)
  if (kind === 'unsupported') return o.where === 'sheet' && o.pin ? tr('gate.noPasskeyUsePin') : tr('gate.noPasskeyHere') // 시트에 PIN이 있으면 PIN을 권한다
  if (kind !== 'origin') return tr('gate.passkeyCancelled')
  if (!o.rpId) return tr('gate.passkeyWrongOrigin')
  const key: Key = o.where === 'enroll' ? 'gate.passkeyRpEnroll' : o.pin ? 'gate.passkeyRpSheet' : 'gate.passkeyRpSheetNoPin'
  const [a, b] = tr(key, { rp: '\u0000' }).split('\u0000')
  return <>{a}<code className="mono">{o.rpId}</code>{b}</>
}
