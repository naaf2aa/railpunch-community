// 서버 규칙 id → 화면 이름(DESIGN 규칙 이름 줄, 7개 언어)
import { t as tr, type Key } from '../i18n/core'

const RULES = new Set(['del', 'force', 'push-main', 'deploy', 'db', 'secret-read', 'secret-out', 'mail', 'pay', 'sudo', 'gate', 'unparsed'])
/** 서버 규칙 id → 화면 이름. 모르는 id는 「중대 결정」 하나로 */
export const ruleName = (id: string) => (RULES.has(id) ? tr(`gate.rule.${id}` as Key) : tr('gate.decideHead'))
