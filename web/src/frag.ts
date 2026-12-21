// 휴대폰 채널 규약 2 frag1: 'f' 조각 다시 모으기(설계 문서 ①·검토 반영 1).
// 'f'(1) · mid(4, BE) · total(4, BE) · off(4, BE) · data. 복호한 평문을 받은 차례대로 넣는다(rp는 순서 채널).
// 기준 구현은 server/proto2_vectors_test.go의 fragAsm이고, 공용 벡터 testdata/phone-chan2-vectors.json의 FragAssemble과 같은 결과를 낸다.
// 위반(bad 낱말)은 연결을 끊을 이유다. 다 모은 것은 JSON('{' 로 시작)이어야 한다.

export const FRAG = 0x66
export const FRAG_HEAD = 13
export const FRAG_MAX_TOTAL = 32 << 20
export const FRAG_MAX_OPEN = 8

type Buf = { total: number; got: number; parts: Uint8Array[] }

export class FragAsm {
  private open = new Map<number, Buf>()
  private sum = 0
  private maxMid = 0

  /** 평문 하나. '{'면 그대로 json, 'f'면 모으다가 다 되면 json, 그 밖('o' 등)은 아무것도 없음. 위반이면 bad */
  push(pt: Uint8Array): { json?: Uint8Array; bad?: string } {
    if (pt.length === 0 || pt[0] !== FRAG) return pt.length > 0 && pt[0] === 0x7b ? { json: pt } : {}
    if (pt.length < FRAG_HEAD) return { bad: 'short' }
    const v = new DataView(pt.buffer, pt.byteOffset, FRAG_HEAD)
    const mid = v.getUint32(1), total = v.getUint32(5), off = v.getUint32(9)
    const data = pt.subarray(FRAG_HEAD)
    if (data.length === 0) return { bad: 'empty' }
    let b = this.open.get(mid)
    if (off === 0) {
      if (b) return { bad: 'restart' }
      if (mid <= this.maxMid) return { bad: 'mid-order' }
      if (total === 0 || total > FRAG_MAX_TOTAL) return { bad: 'total-range' }
      if (this.open.size >= FRAG_MAX_OPEN) return { bad: 'too-many' }
      if (this.sum + total > FRAG_MAX_TOTAL) return { bad: 'too-much' }
      this.maxMid = mid
      b = { total, got: 0, parts: [] } // 버퍼는 미리 잡지 않고 조각을 모았다가 끝에 한 번 잇는다(휴대폰 메모리)
      this.open.set(mid, b)
      this.sum += total
    } else {
      if (!b) return { bad: 'unknown-mid' }
      if (total !== b.total) return { bad: 'total' }
      if (off !== b.got) return { bad: 'off' }
    }
    if (b.got + data.length > b.total) return { bad: 'over' }
    b.parts.push(data.slice()) // 복호 버퍼와 떼어 둔다
    b.got += data.length
    if (b.got < b.total) return {}
    this.open.delete(mid)
    this.sum -= b.total
    const out = new Uint8Array(b.total)
    let at = 0
    for (const p of b.parts) { out.set(p, at); at += p.length }
    if (out[0] !== 0x7b) return { bad: 'not-json' }
    return { json: out }
  }
}
