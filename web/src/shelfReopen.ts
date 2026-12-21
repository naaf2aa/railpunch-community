// 보관함 「다시 열기」(Codex를 Claude만큼 7, 1.2.0). 순수 판정(scripts/shelfReopen.test.ts)
// 서버가 대화 번호를 남긴 Claude·Codex 항목만 다시 연다. 12/10 이전에 보관한 Codex는 번호가 없어 단추가 없다
// 이지 비서 항목(kind "assistant", 서버 ShelfItem.kind)은 다시 열지 않는다: 서버도 409 assistant로 막는다(easy-F1)
type Item = { agent?: string; claudeSession?: string; codexSession?: string; kind?: string }

export const canReopen = (it: Item) =>
  it.kind !== 'assistant' && ((it.agent === 'claude' && !!it.claudeSession) || (it.agent === 'codex' && !!it.codexSession))

/** 단추 툴팁 열쇠: 이어 가는 명령이 에이전트마다 다르다 */
export const reopenTip = (it: Item) => (it.agent === 'codex' ? 'shelf.pickUpCodex' : 'shelf.pickUpThisConversation') as 'shelf.pickUpCodex' | 'shelf.pickUpThisConversation'
