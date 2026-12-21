// 새 요청 권한 칸(서버 createReq.permission, main.go validPermission). 순수 판정(scripts/permission.test.ts)
// 12/13 사용자 결정 「「묻기」는 늘 묻게」(1.4.1): ask는 서버가 Claude --permission-mode default로 열어 사용자 시작 모드(auto 등)를 덮는다.
// agent-default는 권한 인자 없이(1.4.0까지의 「묻기」): 자동 모드를 쓰는 사람용. Codex는 ask·agent-default 모두 config.toml 그대로.
export type Permission = 'ask' | 'auto-edit' | 'agent-default'
export const PERMISSION_CHOICES: Permission[] = ['ask', 'auto-edit', 'agent-default']

/** 세션 meta의 값 → 칸. 없거나 모르는 값은 agent-default: 세션이 연 세션·이지 비서·옛 서버 세션은 권한 인자 없이 떴다 */
export const toPermission = (x: unknown): Permission => (x === 'ask' || x === 'auto-edit' || x === 'agent-default' ? x : 'agent-default')

/** 칸 이름 문구 키. 「설정 따르기」는 에이전트 이름을 붙인다(「알아서」·모름이면 에이전트) */
export const permissionKey = (p: Permission, agent?: string) =>
  p === 'ask' ? 'model.askEveryTime' as const
    : p === 'auto-edit' ? 'model.autoAllowFileEdits' as const
      : agent === 'codex' ? 'model.followCodexSettings' as const
        : agent === 'claude' ? 'model.followClaudeSettings' as const
          : 'model.followAgentSettings' as const
