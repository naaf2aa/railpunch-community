// 문구 속 Mac 이름(1.2.0, DESIGN 「여러 Mac」의 「문구 속 Mac 이름」, 설계 문서)
// 일꾼 Mac이 붙어 있을 때만 named.* 글을 쓰고 {name}에 그 Mac 이름(이 Mac이면 「이 Mac」)을 넣는다. 일꾼이 없으면 지금 글 그대로.
// 영어·스페인어·프랑스어는 「the Mac」처럼 관사가 붙어 「Mac」 자리만 바꿀 수 없어 named.* 글을 따로 둔다.
import { t as tr, type Key } from './i18n/core'
import type { MacTag } from './model'
import { isHere, macLabel, namedKey, upFirst } from './macLabel'

let multi = false
/** App이 그릴 때마다 알려 준다(일꾼이 하나라도 화면에 나오면 true) */
export const setMultiMac = (on: boolean) => { multi = on }
export const multiMacOn = () => multi

type Named = 'quickRequest.uploadFailed' | 'quickRequest.macAlwaysNew' | 'useDispatcher.savedOnThisDevice' | 'menu.needLive' | 'tags.noSession'
  | 'outputs.notAllowed' | 'sound.downHint' | 'health.title' | 'notify.health' | 'health.macState' | 'health.chipLabel'

/** 그 Mac의 이름. 없으면(이 Mac) 「이 Mac」. menu면 16자 넘을 때 말줄임(전체는 툴팁에) */
export const nameOfMac = (mac?: Pick<MacTag, 'name'> | null, menu = false) => macLabel(mac, tr('mac.hereInline'), menu)

/** 일꾼이 있으면 named 글에 Mac 이름을 넣고, 없으면 원래 글 */
export function mtr(key: Named, mac?: Pick<MacTag, 'name'> | null, vars?: Record<string, string | number>, menu = false): string {
  if (!multi) return tr(key, vars)
  const out = tr(namedKey(key) as Key, { ...vars, name: nameOfMac(mac, menu) })
  // 「this Mac …」처럼 here 글이 문장 첫머리에 올 때만 대문자로. 사용자가 지은 이름(「mini」)은 그대로 둔다
  return isHere(mac) ? upFirst(out) : out
}
