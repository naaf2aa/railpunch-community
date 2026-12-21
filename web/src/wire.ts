// 한 연결의 데이터 채널 보내기·받기(rtcLink·rtc 시험 화면이 같이 쓴다). 규약 2에서 node 시험을 위해 rtcLink.ts에서 떼어 냈다.
import type { Codec } from './pq.ts'
import { FRAG, FragAsm } from './frag.ts'

const enc = new TextEncoder()
const dec = new TextDecoder()
/** rx: 인증된 프레임 하나를 받을 때마다(조각 하나도). 살아 있음 판단은 이것으로 한다(규약 2 검토 반영 1) */
type WireHandlers = { text: (m: Record<string, unknown>, size: number) => void; bin: (b: Uint8Array) => void; fail: (why: string) => void; firstOpen?: () => void; rx?: () => void }

/** 한 연결의 데이터 채널 보내기·받기. 모든 메시지를 0xE1 프레임으로 감싸고, 평문·어긋난 프레임은 끊는다.
 *  규약 2 frag1: 복호한 평문이 'f'면 모아서(frag.ts) 다 되면 JSON으로 넘긴다. 위반이면 끊는다 */
export class Wire {
  readonly dc: RTCDataChannel
  readonly codec: Codec
  private h: WireHandlers
  private asm = new FragAsm()
  private dead = false
  private opened = false
  constructor(dc: RTCDataChannel, codec: Codec, h: WireHandlers) { this.dc = dc; this.codec = codec; this.h = h }

  send(v: object) {
    if (this.dead || this.dc.readyState !== 'open') return
    const json = JSON.stringify(v)
    // seq는 seal을 부르는 순간 매겨지고, 끝나는 순서도 부른 순서다
    this.codec.seal(enc.encode(json)).then(
      (f) => { if (!this.dead && this.dc.readyState === 'open') this.dc.send(f as Uint8Array<ArrayBuffer>) },
      (e: Error) => this.fail(e.message),
    )
  }

  receive(ev: MessageEvent) {
    if (this.dead) return
    if (typeof ev.data === 'string') return this.fail('pq: 평문 프레임 거절') // i18n-ok
    this.codec.open(new Uint8Array(ev.data as ArrayBuffer)).then(
      (pt) => {
        if (this.dead) return
        if (!this.opened) { this.opened = true; this.h.firstOpen?.() }
        this.h.rx?.()
        if (pt[0] === FRAG) { // 'f' 조각: 0x7b 검사보다 먼저(아니면 터미널 출력으로 흘러감)
          const r = this.asm.push(pt)
          if (r.bad) return this.fail(`frag: ${r.bad}`) // i18n-ok
          if (!r.json) return
          pt = r.json
        }
        if (pt[0] !== 0x7b) return this.h.bin(pt) // '{'가 아니면 터미널 출력
        let m: Record<string, unknown>
        try { m = JSON.parse(dec.decode(pt)) } catch { return this.fail('pq: JSON 해석 실패') } // i18n-ok
        this.h.text(m, pt.length)
      },
      (e: Error) => this.fail(e.message),
    ).catch((e) => console.error(e)) // 화면 처리기 안의 오류는 연결 문제가 아니라 끊지 않는다
  }

  close() { this.dead = true }
  private fail(why: string) {
    if (this.dead) return
    this.dead = true
    this.h.fail(why)
  }
}
