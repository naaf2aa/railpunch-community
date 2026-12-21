// 다른 Mac 세션에 보내기(1.2.0 ⑧, DESIGN 「다른 Mac 세션에 보내기」): 서버 code → 문구 키. 브라우저 API를 쓰지 않아 node 시험이 읽는다.
export type PeerErrKey = 'err_offline' | 'err_tooMany' | 'err_full' | 'err_shell' | 'err_peerOnly' | 'err_tooLong'

const KEYS: Record<string, PeerErrKey> = {
  offline: 'err_offline', 'too-many': 'err_tooMany', full: 'err_full', shell: 'err_shell', 'peer-only': 'err_peerOnly', 'too-long': 'err_tooLong',
}

/** 아는 code면 peerSend.* 키, 모르면 undefined(서버 error 글을 그대로 보인다) */
export const peerErrKey = (code: unknown): PeerErrKey | undefined =>
  typeof code === 'string' && Object.hasOwn(KEYS, code) ? KEYS[code] : undefined

/** 받는 쪽 카드: 다른 Mac 세션이 보낸 글인가(서버 PendingMsg peerMac·peerFrom) */
export const fromPeer = (m: { peerMac?: string; peerFrom?: string }) => !!m.peerMac && !!m.peerFrom
