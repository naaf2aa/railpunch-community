import { HOLD, MS_PER_DRAWING, pen } from '../../brand/character/pen/pen.mjs'

const motions = ['yawn', 'walk', 'cap', 'read', 'wave'] as const
const slot = 9000
const duration = 4800

// 4.8초 동작 뒤에는 기본 자세로 쉰다. 쉬는 동안은 다음 동작 시작 때만 깨운다.
export function cabinFrame(ms: number, dark: boolean) {
  const within = ms % slot
  const moving = within < duration
  const motion = moving ? motions[Math.floor(ms / slot) % motions.length] : null
  const a = moving ? 2 * Math.PI * (within / duration) : 0
  const u = Math.sin(a / 2) ** 2
  const v = Math.sin(3 * a)
  const pose = { ...HOLD.base }
  let x = 0

  switch (motion) {
    case 'yawn':
      pose.headTilt = -15 * u
      pose.brimDy = 6 * u
      pose.eyes = u > .35 ? 'shut' : 'dot'
      pose.mouth = u > .4 ? 'o' : 'line'
      pose.lA0 -= 32 * u
      pose.lA1 += 145 * u
      pose.lean = -3 * u
      break
    case 'walk': {
      const swing = Math.sin(8 * a)
      const direction = Math.cos(a)
      x = 48 * Math.sin(a)
      pose.stride = swing * direction
      pose.lean = 1.5 * direction
      pose.headTilt = 6 * direction
      pose.rA0 -= 21 * swing
      pose.rA1 = -22 - 23 * swing
      pose.lA0 += 20 * swing
      pose.lA1 = 20 * swing
      break
    }
    case 'cap':
      pose.lA0 -= 138 * u
      pose.lA1 += 140 * u
      pose.brimDy = -8 * u
      pose.headTilt = 10 * u
      pose.eyes = u > .8 ? 'smile' : 'dot'
      break
    case 'read':
      pose.rA0 += 18 * u
      pose.lA0 -= 24 * u
      pose.rA1 -= 52 * u
      pose.lA1 += 115 * u
      pose.headTilt = 14 * u + 4 * u * v
      pose.tRot = -10 * (1 - u) + 5 * u * v
      pose.readMix = u * u * (3 - 2 * u)
      pose.eyes = u > .6 ? 'down' : 'dot'
      break
    case 'wave':
      pose.rA0 += 71 * u
      pose.rA1 += u * (212 + 24 * v)
      pose.ticket = 'bag'
      pose.mouth = 'smile'
      pose.eyes = u > .5 ? 'smile' : 'dot'
      pose.headTilt = -9 * u
      break
  }

  const figure = pen(pose, dark ? 'dark' : 'light', { k: 1.2, breath: 1.7 * u })
  return {
    svg: `<g transform="translate(${x} 0)">${figure}</g>`,
    delay: moving ? MS_PER_DRAWING : slot - within,
  }
}
