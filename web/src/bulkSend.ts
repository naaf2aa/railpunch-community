// 대기 메시지 「모두 보내기」(1.2.0, 12/10 사용자 요청, 이름은 검토): 보내기 전 확인 건을 받은 순서대로 하나씩 보낸다.
// - 앞 것이 끝난 뒤 다음(서버 deliverNow가 붙여넣기~Enter를 한 번에 하나씩 넣는다)
// - 하나라도 실패(409 치던 글·권한 창 등)하면 거기서 멈춘다. 남은 건은 그대로 대기
// - 그사이 이미 처리된 건(404: 자동 전달·다른 화면에서 보냄·버림)은 건너뛴다
// - 자동 전달 예정(auto) 건은 대상이 아니다(저절로 간다)

export interface BulkItem { id: string; at: string; auto?: boolean }

/** 보낼 차례: 보내기 전 확인 건만, 받은 때(at) 오래된 것부터. 같으면 원래 순서 */
export function bulkOrder<T extends BulkItem>(items: readonly T[]): T[] {
  return items.map((m, i) => ({ m, i })).filter(({ m }) => !m.auto)
    .sort((a, b) => (Date.parse(a.m.at) || 0) - (Date.parse(b.m.at) || 0) || a.i - b.i).map(({ m }) => m)
}

export interface BulkResult { sent: number; skipped: number; failedId?: string; error?: unknown; left: number }

/**
 * ids를 차례로 send. 실패하면 멈추고 실패한 id·남은 건수(실패한 것 포함)를 돌려준다.
 * gone(e)가 참인 실패(이미 처리됨)는 건너뛴다. onStep(done, n): 한 건 끝날 때마다(보냄·건너뜀)
 */
export async function sendInOrder(ids: readonly string[], send: (id: string) => Promise<unknown>, gone: (e: unknown) => boolean, onStep?: (done: number, n: number) => void): Promise<BulkResult> {
  let sent = 0, skipped = 0
  for (let i = 0; i < ids.length; i++) {
    try { await send(ids[i]); sent++ } catch (e) {
      if (!gone(e)) return { sent, skipped, failedId: ids[i], error: e, left: ids.length - i }
      skipped++
    }
    onStep?.(i + 1, ids.length)
  }
  return { sent, skipped, left: 0 }
}
