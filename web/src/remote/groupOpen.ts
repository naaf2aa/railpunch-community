// 그룹 모두 접속 결과 한 줄(DESIGN ⑧): 「N개를 열었습니다 · M개는 확인이 필요해 열지 않았습니다 · K개는 열지 못했습니다」.
// 0개인 조각은 뺀다. recheck·hostkey-unapproved = 확인 필요, failed = 열지 못함. gate-required는 휴대폰 흐름이라 세지 않는다.
import { t as tr } from '../i18n/core'
import type { GroupOpenResult } from './api'

export function openAllCounts(rs: GroupOpenResult[]) {
  let opened = 0, need = 0, failed = 0
  for (const r of rs) {
    if (r.result === 'opened') opened++
    else if (r.result === 'recheck' || r.result === 'hostkey-unapproved') need++
    else if (r.result !== 'gate-required') failed++
  }
  return { opened, need, failed }
}

export function openAllToast(rs: GroupOpenResult[]): string {
  const c = openAllCounts(rs)
  const parts = [
    c.opened ? tr('remote.allOpened', { n: c.opened }) : '',
    c.need ? tr('remote.allNeed', { n: c.need }) : '',
    c.failed ? tr('remote.allFailed', { n: c.failed }) : '',
  ].filter(Boolean)
  return parts.length ? parts.join(' · ') : tr('remote.allNone')
}
