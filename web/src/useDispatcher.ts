import { useCallback, useRef } from 'react'
import { markSubSent, subOnlyN } from './subOnly.ts'
import { chromeSend } from './chromeRules.ts'
import { AGENT_LABEL, defaultProject, getProjects, isShell, matchProjects, nextId, noteIssued, project, type Agent, type DispatchMark, type Project, type Ticket, type TierMark } from './model'
import type { RequestInput } from './QuickRequest'
import { api, ApiError, RTC, type DispatchOut } from './live'
import { t as tr } from './i18n/core'
import { mtr } from './macName'
import { playSound } from './sounds'
import { arrivalStatus, canContinue, continuePatch, reusable, waiting } from './reuseTicket'
import { raiseSessionWindow } from './appBridge'
import { rememberFailKey } from './permCard'

type Send = (a:
  | { type: 'add'; ticket: Ticket }
  | { type: 'patch'; id: string; patch: Partial<Ticket> }
  | { type: 'replace'; id: string; tickets: Ticket[] }) => void

const THINK_MS = 1600

type Hint = DispatchOut['tasks'][number] & { dispatcher?: string; model?: string }

/** 맡길 에이전트: 디스패처가 정했으면 그것, 「알아서」인데 못 정했으면 Claude, 아니면 고른 그대로 */
const agentOf = (input: RequestInput, hint?: Hint): Agent =>
  hint?.agent === 'claude' || hint?.agent === 'codex' ? hint.agent : input.agent === 'auto' ? 'claude' : input.agent

/** 공들이기(M1): 디스패처가 정했으면 그것(서버가 요청 tier > 프로젝트 기본값 > 판단 > normal 순으로 이미 거름).
 *  디스패처를 거치지 않았으면 고른 칸 > 프로젝트 기본값. 둘 다 없으면 보내지 않는다(서버 기본 = 보통). 셸은 없음 */
const tierOf = (input: RequestInput, p: Project, hint?: Hint): TierMark | undefined => {
  if (isShell(agentOf(input, hint))) return undefined
  const base: TierMark | undefined = hint?.tier ? { tier: hint.tier, by: hint.tierBy ?? 'auto', why: hint.tierWhy || undefined, code: hint.tierReason?.code }
    : input.tier && input.tier !== 'auto' ? { tier: input.tier, by: 'user', code: 'user' }
    : p.tier ? { tier: p.tier, by: 'project', code: 'project' } : undefined
  // 고급(1.1.0): 고른 모델·강도가 세 칸보다 먼저. 고르지 않은 쪽은 세 칸 매핑대로
  if (input.model || input.effort) return { ...(base ?? { tier: 'normal' }), by: 'user', code: 'user', why: undefined, model: input.model, effort: input.effort }
  return base
}

/** 디스패처. 서버가 붙어 있으면 서버의 진짜 디스패처(Claude)가 정하고, 없으면 낱말 규칙으로 흉내 낸다. */
/** 토스트 글자 단추: 그 프로젝트 설정의 「허용한 폴더」 칸을 연다(③) */
export interface ToastAct { label: string; project: string }

export function useDispatcher(tickets: Ticket[], send: Send, online: boolean, onCreated: (id: string) => void, live: string | null, notice?: (msg: string, act?: ToastAct) => void) {
  const ref = useRef(tickets)
  ref.current = tickets
  const noteLine = (id: string, line: string) => { const now = ref.current.find((x) => x.id === id); if (now) send({ type: 'patch', id, patch: { output: [...now.output, line] } }) }
  // 고른 세션·이어 보내기에 글 넣기(1.2.0 줄 세우기 검토): 확인 필요이거나 앞에 줄이 있으면 서버가 202 queued로 줄에 세운다 → 「줄에 섬」 한 줄.
  // 줄이 차면 429 → 「줄이 찼습니다」 알림 + 보내지 않았다는 한 줄. 다른 실패는 예전처럼 조용히(세션 출력에 서버 오류가 남음)
  const putInput = (id: string, liveId: string, text: string) => {
    if (!live) return
    api.input(live, liveId, text).then((r) => {
      if (r && typeof r === 'object' && r.queued) noteLine(id, tr('useDispatcher.queued'))
    }).catch((e) => {
      if (!(e instanceof ApiError && e.status === 429)) return
      void playSound('err')
      notice?.(tr('useDispatcher.queueFull'))
      noteLine(id, tr('useDispatcher.queueFullLine', { text }))
    })
  }
  const seq = useRef(1)
  const remembering = useRef(new Set<string>()) // 폴더 기억(③)을 보내는 중인 요청(세션:요청 번호)
  // 접수 중인 요청의 원래 입력(「알아서」 에이전트를 잃지 않게)과, 확인을 기다리는 디스패처 판단
  const inputs = useRef(new Map<string, RequestInput>())
  const plans = useRef(new Map<string, { input: RequestInput; ps: Project[]; tasks: Hint[] }>())

  // 서버가 있으면 진짜 세션을 연다(다시 쓰는 세션은 reuseOld가 맡는다)
  const launch = useCallback(
    async (t: Ticket) => {
      if (!live || t.status === 'queued' || !t.projectId || t.route?.reused) return
      try {
        const s = await api.create(live, t)
        send({ type: 'patch', id: t.id, patch: { liveId: s.id } })
      } catch (e) {
        void playSound('err')
        // 체험이 끝나 새 세션이 막힘(402): Mac 화면은 설정 → 라이선스로, 휴대폰은 Mac에서 확인하라고만(구매 안내 없음)
        const msg = e instanceof ApiError && e.status === 402 ? (live === RTC ? tr('license.blockedPhone') : tr('license.blockedMac')) : tr('useDispatcher.couldntStartTheSession', { message: (e as Error).message })
        send({ type: 'patch', id: t.id, patch: { status: 'done', doneAt: Date.now(), output: [...t.output, msg] } })
      }
    },
    [live, send],
  )

  // 노는 세션을 다시 쓴다(1.1.4): build가 그 티켓 번호로 만든 t를 새로 넣지 않고, 옛 티켓에 글을 이어 붙인 뒤 그 세션에 보낸다
  const reuseOld = useCallback(
    (t: Ticket) => {
      const old = ref.current.find((x) => x.id === t.id)
      if (!old) return
      send({ type: 'patch', id: old.id, patch: continuePatch(old, [...t.output.slice(0, -1), tr('useDispatcher.continued', { text: t.text })], online) })
      if (live && old.liveId) {
        api.input(live, old.liveId, t.text).catch((e) => {
          void playSound('err')
          const now = ref.current.find((x) => x.id === old.id) ?? old
          send({ type: 'patch', id: old.id, patch: { output: [...now.output, tr('useDispatcher.couldntStartTheSession', { message: (e as Error).message })] } })
        })
      }
    },
    [live, send, online],
  )

  const build = useCallback(
    (input: RequestInput, p: Project, pool: Ticket[], dispatched: boolean, hint?: Hint): Ticket => {
      // Chrome 켜기는 새 세션에만 붙는다(다시 쓰는 세션에는 못 붙임): 켰으면 새로 연다
      const forceNew = !!input.compactLimit || input.target === 'new' || (!!input.chrome && !dispatched)
      const agent = agentOf(input, hint)
      // 낱말 규칙은 프로젝트만 고른다. 같은 과제라는 서버 판단이 없으면 새 세션을 연다.
      const old = forceNew ? undefined : reusable(pool, hint, p.id, agent, !!live)
      const id = old ? old.id : nextId(pool, p)
      if (!old) noteIssued(id)
      const route = { session: id, reused: !!old, cleared: false }
      const text = hint?.text || input.text
      // 디스패처가 에이전트를 고른 기록: 세션 meta.dispatch로 저장돼 목록에 돌아온다(S38)
      const mark: DispatchMark | undefined = hint?.agent ? { agent: hint.agent, by: hint.agentBy ?? (input.agent === 'auto' ? 'auto' : 'user'), why: hint.agentWhy, reason: hint.agentReason, dispatcher: hint.dispatcher, model: hint.model } : undefined
      return {
        id,
        projectId: p.id,
        text,
        createdAt: Date.now(),
        status: arrivalStatus(online),
        agent,
        dispatch: mark,
        tierMark: tierOf(input, p, hint),
        chrome: chromeSend({ chrome: input.chrome, agent, dispatched, reused: !!old }) || undefined,
        cmd: input.cmd,
        compactLimit: input.compactLimit,
        permission: input.permission,
        attachments: input.attachments,
        route,
        dispatched,
        why: hint?.why,
        output: [
          ...(hint?.why ? [tr('useDispatcher.dispatcher', { why: hint.why })] : []),
          ...(mark?.by === 'auto' ? [tr('useDispatcher.agentPicked', { agent: AGENT_LABEL[mark.agent], why: mark.why ?? '' })] : []),
          ...(!online
            ? [mtr('useDispatcher.savedOnThisDevice', null)]
            : [route.reused ? tr('useDispatcher.startingInSession', { session: route.session }) : tr('useDispatcher.startingInANew')]),
        ],
      }
    },
    [online, live],
  )

  const resolve = useCallback(
    (tempId: string, input: RequestInput, ps: Project[], hints?: Hint[]) => {
      let pool = ref.current.filter((t) => t.id !== tempId)
      const made: Ticket[] = []
      for (const [i, p] of ps.entries()) {
        const t = { ...build(input, p, pool, true, hints?.[i]), group: ps.length > 1 ? tempId : undefined }
        made.push(t)
        pool = [t, ...pool]
      }
      // 다시 쓰는 티켓은 새로 넣지 않는다(번호 유지). 나머지만 접수 칸 자리에 넣는다
      const fresh = made.filter((t) => !t.route?.reused)
      made.filter((t) => t.route?.reused).forEach(reuseOld)
      send({ type: 'replace', id: tempId, tickets: fresh })
      onCreated(made[0].id)
      fresh.forEach((t) => void launch(t))
    },
    [build, send, onCreated, launch, reuseOld],
  )

  const submit = useCallback(
    (input: RequestInput) => {
      void playSound('sent')
      if (typeof input.target === 'object') {
        const id = input.target.continueId
        const t = ref.current.find((x) => x.id === id)
        // 고른 세션이 같은 종류일 때만 이어 보낸다(에이전트 요청은 셸에 안 들어감). 아니면 「알아서」로 새로 정한다
        if (canContinue(t, input.agent, !!input.target.picked)) {
          // 사람이 고른 세션(1.2.0 「있는 세션」)은 대기·확인 필요 상태를 그대로 둔다(차례가 오거나 창이 풀리면 보냄). 이어 보내기는 예전처럼 일하는 중으로
          const status = input.target.picked && (t.status === 'queued' || waiting(t)) ? t.status : 'running'
          send({ type: 'patch', id, patch: { status, doneAt: undefined, output: [...t.output, tr('useDispatcher.continued', { text: input.text })] } })
          onCreated(id)
          if (input.target.picked) markSubSent(id, subOnlyN(t)) // 서브에이전트만 일하는 세션이면 그 세션 화면에 안내 줄
          if (input.target.picked) raiseSessionWindow(id) // 그 세션이 따로 창으로 열려 있으면 앞으로(없으면 새 창을 열지 않음)
          const say = isShell(t.agent) ? input.cmd : input.text // 셸에는 '$ '를 뗀 명령만
          if (t.liveId && say) putInput(id, t.liveId, say)
          return
        }
        if (input.target.picked) {
          // 고른 사이 끝남 등으로 보낼 수 없게 됐다: 새 세션을 만들지 않고 보내지 않았다고 그 세션에 적는다
          void playSound('err')
          const cur = ref.current.find((x) => x.id === id)
          if (cur) { send({ type: 'patch', id, patch: { output: [...cur.output, tr('useDispatcher.pickedNotSent', { text: input.text })] } }); onCreated(id) }
          return
        }
        input = { ...input, target: 'auto' }
      }
      const fixed = input.projectId !== 'auto' ? project(input.projectId) : undefined
      // 프로젝트도 에이전트도 정해졌으면 디스패처를 거치지 않는다. 「알아서」 에이전트면 프로젝트를 골랐어도 서버에 묻는다(W50)
      const autoTier = !input.chrome && input.tier === 'auto' && !input.model && !input.effort && !fixed?.tier && !isShell(input.agent)
      if (fixed && ((input.agent !== 'auto' && !autoTier) || !live)) {
        const t = build(input, fixed, ref.current, false)
        send({ type: 'add', ticket: t })
        void launch(t)
        onCreated(t.id)
        return
      }
      const tempId = `접수-${seq.current++}` // i18n-ok
      inputs.current.set(tempId, input)
      send({
        type: 'add',
        ticket: {
          id: tempId, projectId: null, text: input.text, createdAt: Date.now(), status: 'dispatching',
          agent: agentOf(input), compactLimit: input.compactLimit, permission: input.permission, attachments: input.attachments, dispatched: true,
          output: [tr('useDispatcher.dispatcherChecking')],
        },
      })
      onCreated(tempId)
      // 낱말 규칙(서버가 없거나 디스패처가 실패했을 때). 어느 프로젝트에도 안 맞으면 기본 프로젝트로 보낸다.
      const byWords = async () => {
        let use = input
        // 「알아서」인데 디스패처가 없거나 실패: 설치된 쪽으로(둘 다면 선호, 하나면 그쪽, 모르면 Claude). 하나도 없으면 안내하고 멈춘다
        if (input.agent === 'auto' && live) {
          const prefs = await api.dispatchPrefs(live).catch(() => null)
          const has = prefs?.installed
          if (has && !has.claude && !has.codex) {
            inputs.current.delete(tempId)
            send({ type: 'patch', id: tempId, patch: { status: 'done', doneAt: Date.now(), output: [tr('useDispatcher.noAgentFound')] } })
            return
          }
          const agent: Agent = has?.claude && has?.codex ? (prefs?.prefer === 'codex' ? 'codex' : 'claude') : has?.codex ? 'codex' : 'claude'
          use = { ...input, agent }
        }
        if (fixed) return resolve(tempId, use, [fixed])
        const found = matchProjects(input.text)
        resolve(tempId, use, found.length ? found : [defaultProject()])
      }
      if (!live) {
        window.setTimeout(() => void byWords(), THINK_MS)
        return
      }
      const pick = input.agent === 'auto' || input.agent === 'claude' || input.agent === 'codex' ? input.agent : undefined
      api.dispatch(live, input.text, pick, isShell(input.agent) ? undefined : input.tier ?? 'auto').then(
        (out) => {
          if (out.ask && !fixed) {
            // 정말 모를 때만 묻는다. 고르면 answer()가 그 프로젝트로 보낸다.
            send({
              type: 'patch', id: tempId, patch: {
                status: 'needs',
                need: { kind: 'dispatch', question: out.ask, options: getProjects().map((p, i) => ({ id: p.id, label: p.name, primary: i === 0 })) },
                output: [tr('useDispatcher.dispatcherAsking')],
              },
            })
            return
          }
          const extra = { dispatcher: out.by, model: out.model }
          let tasks: Hint[]
          let ps: Project[]
          if (fixed) {
            // 고른 프로젝트로 보낸다. 디스패처에게서는 에이전트만 받고, 다시 쓸 세션은 같은 프로젝트일 때만
            const t = out.tasks.find((x) => x.project === fixed.id) ?? out.tasks[0]
            tasks = [{ ...(t ?? { project: fixed.id, text: '', reuse: '', clear: false, why: '' }), ...extra, project: fixed.id, text: '', why: '', reuse: out.tasks.length === 1 && !out.ask && t?.project === fixed.id ? t.reuse : '' }]
            ps = [fixed]
          } else {
            tasks = out.tasks.filter((t) => project(t.project)).map((t) => ({ ...t, ...extra }))
            if (!tasks.length) return void byWords()
            ps = tasks.map((t) => project(t.project)!)
          }
          if (out.confirm) {
            // Codex가 판단했으면 바로 보내지 않고 한 번 확인받는다(S38)
            plans.current.set(tempId, { input, ps, tasks })
            const plan = tasks.map((t, i) => `${ps[i].name} · ${AGENT_LABEL[agentOf(input, t)]}`).join(', ')
            send({
              type: 'patch', id: tempId, patch: {
                status: 'needs',
                need: { kind: 'dispatchConfirm', question: tr('useDispatcher.confirmPlan', { plan, by: out.by === 'codex' ? 'Codex' : 'Claude' }), options: [{ id: 'go', label: tr('useDispatcher.confirmGo'), primary: true }, { id: 'cancel', label: tr('useDispatcher.confirmCancel') }] },
                output: [tr('useDispatcher.confirmAsking')],
              },
            })
            return
          }
          resolve(tempId, input, ps, tasks)
        },
        () => void byWords(),
      )
    },
    [build, resolve, send, onCreated, launch, live],
  )

  const answer = useCallback(
    (t: Ticket, optionId: string) => {
      if (t.need?.kind === 'dispatch') {
        const p = project(optionId)
        if (!p) return
        const orig = inputs.current.get(t.id)
        resolve(t.id, { text: t.text, projectId: p.id, agent: orig?.agent ?? t.agent, tier: orig?.tier, model: orig?.model, effort: orig?.effort, compactLimit: t.compactLimit, permission: t.permission, attachments: t.attachments, target: 'auto' }, [p])
        return
      }
      if (t.need?.kind === 'dispatchConfirm') {
        const plan = plans.current.get(t.id)
        plans.current.delete(t.id)
        if (optionId === 'go' && plan) resolve(t.id, plan.input, plan.ps, plan.tasks)
        else send({ type: 'patch', id: t.id, patch: { status: 'done', need: undefined, doneAt: Date.now(), output: [...t.output, tr('useDispatcher.confirmCanceled')] } })
        return
      }
      // 진짜 세션이 기다리는 것(권한·질문)은 서버에 요청 번호와 함께 답한다. 권한은 훅 결정으로 간다.
      if (live && t.liveId && t.need?.reqId && (t.need.kind === 'permission' || t.need.kind === 'question')) {
        // 선택지 번호: opt:n(질문 선택지) · always:n(n번째 제안만) · deny-why(이유 적고 거절) · other(직접 입력) · answers:{…}(질문 카드)
        // 폴더 기억(③ 「이 프로젝트에서 계속 허용」): 이번 요청을 허용하고 그 폴더를 프로젝트에 기억한다. 서버가 거절하면 요청은 그대로 두고(띠가 남음) 까닭 한 줄
        if (optionId.startsWith('remember:')) {
          // 보내는 동안 같은 요청에 다시 누르면 무시(두 번째가 「요청 번호가 바뀜」 오류를 띄우지 않게, 코드 감사 참고 ①)
          const key = `${t.liveId}:${t.need.reqId}`
          if (remembering.current.has(key)) return
          remembering.current.add(key)
          const index = Number(optionId.slice(9))
          const name = project(t.projectId)?.name ?? ''
          void api.answer(live, t.liveId, 'remember-dir', index, t.need.reqId).then(() => {
            send({ type: 'patch', id: t.id, patch: { status: 'running', need: undefined } })
            notice?.(tr('perm.remembered', { project: name }), t.projectId ? { label: tr('perm.openProjectSettings'), project: t.projectId } : undefined)
          }, (e: unknown) => {
            const k = rememberFailKey(e instanceof ApiError ? e.reason : undefined)
            notice?.(k ? tr(k) : (e as Error).message)
          }).finally(() => remembering.current.delete(key))
          return
        }
        let choice = optionId, index = 0
        const extra: { message?: string; answers?: Record<string, string | string[]> } = {}
        if (optionId.startsWith('opt:')) [choice, index] = ['option', Number(optionId.slice(4))]
        else if (optionId.startsWith('always:')) [choice, index] = ['always', Number(optionId.slice(7))]
        else if (optionId.startsWith('answers:')) [choice, extra.answers] = ['answers', JSON.parse(optionId.slice(8))]
        else if (optionId === 'deny-why') {
          const why = window.prompt(tr('choice.denyWhyPrompt'))
          if (why === null) return
          ;[choice, extra.message] = ['deny', why]
        } else if (optionId === 'other') {
          const text = window.prompt(tr('choice.otherPrompt'))?.trim()
          const q = t.need.questions?.[0]?.question ?? t.need.question
          if (!text) return
          ;[choice, extra.answers] = ['answers', { [q]: text }]
        }
        send({ type: 'patch', id: t.id, patch: { status: 'running', need: undefined } })
        void api.answer(live, t.liveId, choice, index, t.need.reqId, extra).catch((e) => alert(e.message))
        return
      }
      const said = optionId === 'deny' ? tr('useDispatcher.denied') : optionId === 'allow-all' ? tr('useDispatcher.allowedForOrder') : tr('useDispatcher.allowed')
      send({
        type: 'patch', id: t.id, patch: {
          status: 'running', need: undefined, output: [...t.output, said],
          permission: optionId === 'allow-all' ? 'auto-edit' : t.permission,
        },
      })
    },
    [resolve, send, live],
  )

  const followUp = useCallback(
    (t: Ticket, text: string) => {
      void playSound('sent')
      send({ type: 'patch', id: t.id, patch: { status: 'running', doneAt: undefined, output: [...t.output, tr('useDispatcher.continued', { text })] } })
      if (t.liveId) putInput(t.id, t.liveId, text)
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [send, live],
  )

  return { submit, answer, followUp }
}
