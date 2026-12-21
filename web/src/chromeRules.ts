// 「Chrome 켜기」(1.2.0, DESIGN 「### Chrome 켜기」, 서버 chrome.go 검토). 판정만 모은 순수 파일(scripts/chromeRules.test.ts).
// Mac 화면만(휴대폰 웹에는 칸·메뉴·표시가 모두 없음), Claude Code만, 다른 Mac 세션은 뺀다.

/** 요청 창 「고급」의 스위치를 보이나. 「알아서」 프로젝트는 디스패처를 거쳐 서버가 chrome을 버리므로 숨긴다(기획 12/10 「알아서로 보낼 때는 싣지 않음」) */
export const chromeSwitch = (o: { phone: boolean; agent: string; remote: boolean; projectId: string }) =>
  !o.phone && !o.remote && o.agent === 'claude' && o.projectId !== 'auto'

/** 세션을 만들 때 chrome을 싣나: 스위치를 켰고, Claude이고, 디스패처를 거치지 않은 새 세션일 때만 */
export const chromeSend = (o: { chrome?: boolean; agent: string; dispatched: boolean; reused: boolean }) =>
  !!o.chrome && o.agent === 'claude' && !o.dispatched && !o.reused

const BUSY = new Set(['running', 'needs', 'queued', 'dispatching'])
/** 세션 메뉴 「Chrome 켜고 다시 열기…」: 숨김(휴대폰·Claude 아님·다른 Mac·이미 켜짐·실시간 아님)과 꺼짐(일하는 중·확인 필요·대기, 줄 선 글).
 *  why: 꺼진 까닭(툴팁·409 busy 토스트 글) — busy = 일을 마친 뒤, held = 줄 선 글 */
export function chromeMenu(t: { agent: string; status: string; mac?: unknown; chrome?: boolean; liveId?: string; pending?: unknown[] }, phone: boolean): { hidden: boolean; disabled: boolean; why: 'busy' | 'held' | null } {
  const hidden = phone || t.agent !== 'claude' || !!t.mac || !!t.chrome || !t.liveId
  const why = hidden ? null : BUSY.has(t.status) ? 'busy' : (t.pending?.length ?? 0) > 0 ? 'held' : null
  return { hidden, disabled: hidden || !!why, why }
}

/** 보관함 [다시 열기] 본문: 옛 세션이 Chrome으로 열렸으면 그대로 켜서 보낸다(묻지 않음). 휴대폰은 보내지 않는다 */
export const reopenBody = (it: { chrome?: boolean; agent?: string }, phone: boolean) => (it.chrome && it.agent === 'claude' && !phone ? { chrome: true } : {}) // Codex는 서버가 chrome을 무시

/** 머리줄 「Chrome」 표시: 서버가 chrome: true로 연 세션, Mac 화면에서만 */
export const chromeTag = (t: { chrome?: boolean; mac?: unknown }, phone: boolean) => !phone && !t.mac && !!t.chrome
