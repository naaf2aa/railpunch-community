import { t as tr, type Key } from './i18n/core'

/** 서버가 보내는 "다시 묻지 않기" 제안 하나(server/choices.go PermOpt). */
export interface PermOpt { kind: 'rules' | 'mode' | 'dirs' | 'other'; items?: string[]; mode?: string; scope?: string; text: string; /** 서버가 이 폴더를 프로젝트에 기억해도 된다고 함(DESIGN ③ 서버 목록 5번, 서버 검토 구현 중) */ rememberable?: boolean }
/** 질문 도구의 질문 하나. */
export interface Question { question: string; header?: string; options: { label: string; description?: string }[]; multiSelect?: boolean }

const SCOPES = ['session', 'localSettings', 'projectSettings', 'userSettings', 'cliArg']
const MODES = ['acceptEdits', 'bypassPermissions', 'plan', 'default']

/** 제안을 화면 언어로: "앞으로 묻지 않기: Bash(git push:*) · 이 프로젝트(내 설정)". */
export function suggestLabel(o: PermOpt): string {
  const items = (o.items ?? []).join(', ')
  let what: string
  if (o.kind === 'rules') what = tr('choice.rules', { items })
  else if (o.kind === 'dirs') what = tr('choice.dirs', { items })
  else if (o.kind === 'mode') what = o.mode && MODES.includes(o.mode) ? tr(`choice.mode_${o.mode}` as Key) : tr('choice.modeOther', { mode: o.mode ?? '' })
  else return o.text
  return o.scope && SCOPES.includes(o.scope) ? `${what} · ${tr(`choice.scope_${o.scope}` as Key)}` : what
}
