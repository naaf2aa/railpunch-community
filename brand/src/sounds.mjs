// Deterministic sound generator.
// 발진기(사인·네모·세모, 주파수 지수 변화), 잡음 + 2차 필터(RBJ, WebAudio BiquadFilter와 같은 식), 지수 감쇠 엔벌로프.
// 잡음은 씨앗 있는 난수라 다시 뽑아도 같은 파일이 나온다.

export const RATE = 44100
export const KINDS = ['needs', 'done', 'msg', 'sent', 'up', 'down', 'err']

/** 씨앗 있는 난수(mulberry32) */
function rng(seed) {
  let a = seed >>> 0
  return () => {
    a = (a + 0x6d2b79f5) >>> 0
    let t = a
    t = Math.imul(t ^ (t >>> 15), t | 1)
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61)
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

/** WebAudio의 setValueAtTime(0.0001) → exponentialRamp(peak, a) → exponentialRamp(0.0001, a+d) */
function envAt(x, a, d, peak) {
  const lo = 0.0001
  if (x < 0) return 0
  if (x < a) return lo * Math.pow(peak / lo, x / a)
  if (x < a + d) return peak * Math.pow(lo / peak, (x - a) / d)
  return lo
}

/** 지수 변화(exponentialRampToValueAtTime): from에서 to로 dur 동안, 그 뒤는 to */
const expRamp = (from, to, dur, x) => (!to || x <= 0 ? from : x >= dur ? to : from * Math.pow(to / from, x / dur))

/** 2차 필터 계수(RBJ 오디오 쿡북, WebAudio 명세와 같은 식) */
function biquad(type, f0, q) {
  const w = (2 * Math.PI * Math.min(f0, RATE / 2 - 1)) / RATE
  const cos = Math.cos(w), sin = Math.sin(w)
  let b0, b1, b2, a0, a1, a2
  if (type === 'bandpass') {
    const alpha = sin / (2 * q)
    b0 = alpha; b1 = 0; b2 = -alpha; a0 = 1 + alpha; a1 = -2 * cos; a2 = 1 - alpha
  } else {
    // WebAudio lowpass·highpass의 Q는 dB 단위: alpha = sin / (2 · 10^(Q/20))
    const alpha = sin / (2 * Math.pow(10, q / 20))
    if (type === 'lowpass') { b0 = (1 - cos) / 2; b1 = 1 - cos; b2 = (1 - cos) / 2 } else { b0 = (1 + cos) / 2; b1 = -(1 + cos); b2 = (1 + cos) / 2 }
    a0 = 1 + alpha; a1 = -2 * cos; a2 = 1 - alpha
  }
  return [b0 / a0, b1 / a0, b2 / a0, a1 / a0, a2 / a0]
}

/** 소리 하나를 그리는 판: 길이(초)만큼 0으로 채운 버퍼에 음을 더한다 */
export function render(kind, seed = 1) {
  const len = 0.6
  const buf = new Float32Array(Math.ceil(len * RATE))
  const rand = rng(seed)
  // 1초짜리 잡음 표(아티팩트와 같이 한 번 만들어 돌려 쓴다)
  const noiseTab = new Float32Array(RATE)
  for (let i = 0; i < noiseTab.length; i++) noiseTab[i] = rand() * 2 - 1

  const tone = (t, f, d, o = {}) => {
    const a = o.a ?? 0.005, peak = o.g ?? 0.3, type = o.type ?? 'sine'
    const start = Math.round(t * RATE), end = Math.min(buf.length, Math.round((t + a + d + 0.05) * RATE))
    let phase = 0
    for (let i = start; i < end; i++) {
      const x = (i - start) / RATE
      const freq = expRamp(f, o.to, d, x)
      phase += freq / RATE
      const p = phase - Math.floor(phase)
      const s = type === 'square' ? (p < 0.5 ? 1 : -1) : type === 'triangle' ? 1 - 4 * Math.abs(p - 0.5) : Math.sin(2 * Math.PI * p)
      buf[i] += s * envAt(x, a, d, peak)
    }
  }
  const noise = (t, d, o = {}) => {
    const type = o.type ?? 'highpass', q = o.q ?? 0.7, peak = o.g ?? 0.4
    const start = Math.round(t * RATE), end = Math.min(buf.length, Math.round((t + d + 0.05) * RATE))
    let x1 = 0, x2 = 0, y1 = 0, y2 = 0
    for (let i = start; i < end; i++) {
      const x = (i - start) / RATE
      const [b0, b1, b2, a1, a2] = biquad(type, expRamp(o.f ?? 2000, o.to, d, x), q)
      const xin = noiseTab[(i - start) % noiseTab.length]
      const y = b0 * xin + b1 * x1 + b2 * x2 - a1 * y1 - a2 * y2
      x2 = x1; x1 = xin; y2 = y1; y1 = y
      buf[i] += y * envAt(x, 0.002, d, peak)
    }
  }
  const punch = (t, g = 1) => { noise(t, 0.035, { f: 2500, g: 0.5 * g }); tone(t, 140, 0.06, { g: 0.35 * g, to: 70 }) }
  const tick = (t, g = 1) => noise(t, 0.015, { f: 5000, g: 0.35 * g })

  // 아티팩트 S.punch 그대로(시작 0.02초 여유도 같게)
  const t = 0.02
  const S = {
    needs: () => { punch(t); punch(t + 0.15) },
    done: () => { punch(t); noise(t + 0.09, 0.18, { type: 'bandpass', f: 3000, to: 900, q: 1.2, g: 0.25 }) },
    msg: () => { tick(t, 0.8); tick(t + 0.07, 0.6) },
    sent: () => { tone(t, 95, 0.09, { g: 0.45, to: 60 }); noise(t, 0.07, { type: 'lowpass', f: 900, g: 0.3 }) },
    up: () => { tick(t, 0.5); tick(t + 0.06, 0.7); punch(t + 0.13, 0.7) },
    down: () => { punch(t, 0.6); tick(t + 0.12, 0.5); tick(t + 0.2, 0.3) },
    err: () => { tone(t, 110, 0.07, { type: 'square', g: 0.12 }); tone(t + 0.11, 110, 0.07, { type: 'square', g: 0.12 }) },
  }
  S[kind]()

  // 아티팩트의 음량 100% 기준(master 0.9). 화면은 여기에 (음량/100)^2를 곱한다
  for (let i = 0; i < buf.length; i++) buf[i] = Math.max(-1, Math.min(1, buf[i] * 0.9))
  // 끝의 조용한 부분은 자른다(-60dB 아래), 마지막 5ms는 0으로 서서히
  let last = buf.length - 1
  while (last > 0 && Math.abs(buf[last]) < 0.001) last--
  const out = buf.slice(0, Math.min(buf.length, last + Math.round(0.01 * RATE)))
  const fade = Math.round(0.005 * RATE)
  for (let i = 0; i < fade && i < out.length; i++) out[out.length - 1 - i] *= i / fade
  return out
}

/** 16비트 모노 WAV */
export function wav(samples) {
  const n = samples.length
  const b = Buffer.alloc(44 + n * 2)
  b.write('RIFF', 0); b.writeUInt32LE(36 + n * 2, 4); b.write('WAVE', 8)
  b.write('fmt ', 12); b.writeUInt32LE(16, 16); b.writeUInt16LE(1, 20); b.writeUInt16LE(1, 22)
  b.writeUInt32LE(RATE, 24); b.writeUInt32LE(RATE * 2, 28); b.writeUInt16LE(2, 32); b.writeUInt16LE(16, 34)
  b.write('data', 36); b.writeUInt32LE(n * 2, 40)
  for (let i = 0; i < n; i++) b.writeInt16LE(Math.round(samples[i] * 32767), 44 + i * 2)
  return b
}
