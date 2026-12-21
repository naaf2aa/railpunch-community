// 호스트 OS(R35 B7): 셸 선택지·기본 셸·화면의 OS 이름을 정한다.
// 서버 /api/me의 os(darwin|linux|windows)를 먼저 믿고, 옛 서버(값 없음)면 시험판 빌드가 index.html에 넣은 data-host-preview, 그것도 없으면 Mac으로 본다.
export type HostOS = 'mac' | 'windows' | 'linux'
type HostAgent = 'claude' | 'codex' | 'zsh' | 'bash' | 'shell'

const known = (v: unknown): HostOS | null =>
  v === 'darwin' || v === 'mac' ? 'mac' : v === 'windows' ? 'windows' : v === 'linux' ? 'linux' : null

/** server: /api/me os(없거나 모르는 값이면 무시), built: data-host-preview */
export const hostOSOf = (server?: unknown, built?: unknown): HostOS => known(server) ?? known(built) ?? 'mac'
/** 화면에 붙이는 OS 이름. Mac은 빈 문자열(기존 「이 Mac」 문구를 그대로 쓴다) */
export const hostNameOf = (os: HostOS) => (os === 'windows' ? 'Windows' : os === 'linux' ? 'Linux' : '')
/** 새 세션 에이전트 선택지: Windows는 PowerShell 하나, Linux는 로그인 셸과 bash, Mac은 zsh·bash */
export const agentChoicesOf = (os: HostOS): HostAgent[] =>
  os === 'windows' ? ['claude', 'codex', 'shell'] : os === 'linux' ? ['claude', 'codex', 'shell', 'bash'] : ['claude', 'codex', 'zsh', 'bash']
export const defaultShellOf = (os: HostOS): HostAgent => (os === 'mac' ? 'zsh' : 'shell')
