// 객실에서 사용하는 펜 선 원본의 온몸 그리기 API
declare module '*/character/pen/pen.mjs' {
  type Pose = {
    lean: number, bob: number, headTilt: number, brimDy: number
    rA0: number, rA1: number, lA0: number, lA1: number, tRot: number
    eyes: 'dot' | 'shut' | 'smile' | 'down', mouth: 'line' | 'o' | 'smile'
    ticket: 'r' | 'bag', stride?: number, readMix?: number
  }
  export const HOLD: { base: Pose }
  export const MS_PER_DRAWING: number
  export function pen(pose: Pose, theme: 'light' | 'dark', options: { k: number, breath: number }): string
}
