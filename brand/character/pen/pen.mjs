// 펜 선 차장(12/13 확정, 2D). 원본 그리기 코드. 자세값 → SVG. 그림 파일 다시 뽑기는 README.

export const PAL = {
  light: { ink: '#17191b', paper: '#fbfaf5', bg: '#fbfaf5', wash: '#d9d3c7', buff: '#c9a978', line: '#3a3f46', dark: false },
  dark: { ink: '#ecebe6', paper: '#0e1012', bg: '#0e1012', wash: '#3a3d42', buff: '#b8986b', line: '#5a6068', dark: true },
  // Mac 첫 실행 랜딩(12/13 사용자 「시안대로」): 밝게에서 물칠만 파스텔 네이비. 장면 색이 고정된 화면이라 어둡게 짝은 없다
  navy: { ink: '#17191b', paper: '#fbfaf5', bg: '#fbfaf5', wash: '#8494bd', buff: '#c9a978', line: '#3a3f46', dark: false },
};

export function cap({ cx, top, w, h, ink, paper, sep = 0, badge = true, tilt = 0, dy = 0 }) {
  const bw = w * 0.74, y2 = top + h * 0.62, y3 = y2 + h * 0.2;
  const crown = `M${cx - w / 2},${top + h * 0.12} Q${cx},${top - h * 0.14} ${cx + w / 2},${top + h * 0.12} Q${cx + w / 2 + 1},${top + h * 0.26} ${cx + bw / 2},${y2} L${cx - bw / 2},${y2} Q${cx - w / 2 - 1},${top + h * 0.26} ${cx - w / 2},${top + h * 0.12} Z`;
  const band = `M${cx - bw / 2},${y2 + sep} L${cx + bw / 2},${y2 + sep} L${cx + bw / 2},${y3} L${cx - bw / 2},${y3} Z`;
  const vy = y3 + sep;
  const visor = `M${cx - bw / 2 - 5},${vy} L${cx + bw / 2 + 5},${vy} Q${cx + bw / 2 + 2},${vy + h * 0.3} ${cx},${vy + h * 0.36} Q${cx - bw / 2 - 2},${vy + h * 0.3} ${cx - bw / 2 - 5},${vy} Z`;
  const bW = h * 0.26, bH = h * 0.36, bx = cx - bW / 2, by = top + h * 0.12;
  const bdg = badge ? `<rect x="${bx}" y="${by}" width="${bW}" height="${bH}" rx="${bW * 0.22}" fill="${paper}"/><circle cx="${cx}" cy="${by + bH * 0.34}" r="${bW * 0.19}" fill="${ink}"/>` : '';
  return `<g transform="translate(0 ${dy}) rotate(${tilt} ${cx} ${y3})"><path d="${crown}" fill="${ink}"/><path d="${band}" fill="${ink}"/><path d="${visor}" fill="${ink}"/>${bdg}</g>`;
}

// 작은 표(손에 든 것)
export const ticketShape = (x, y, wd, ht, rot, ink, paper, sw = 3.5) => {
  const n = ht * 0.16;
  return `<g transform="rotate(${rot} ${x + wd / 2} ${y + ht / 2})"><path d="M${x},${y} H${x + wd} V${y + ht / 2 - n} A${n},${n} 0 0 0 ${x + wd},${y + ht / 2 + n} V${y + ht} H${x} V${y + ht / 2 + n} A${n},${n} 0 0 0 ${x},${y + ht / 2 - n} Z" fill="${paper}" stroke="${ink}" stroke-width="${sw}" stroke-linejoin="round"/><circle cx="${x + wd * 0.72}" cy="${y + ht / 2}" r="${Math.max(1.6, ht * 0.11)}" fill="${ink}"/></g>`;
};


export const STATES = ['base', 'listen', 'work', 'ask', 'done', 'handoff', 'rest'];
export const STATE_KO = { base: '기본', listen: '듣는 중', work: '일하는 중', ask: '확인 필요', done: '끝남', handoff: '넘겨받음', rest: '쉬는 중' };
export const ACT_KO = { base: '준비 · 표를 가슴께로 든다', listen: '귀 기울임 · 챙을 살짝 들고 고개를 갸웃', handoff: '넘겨줌 · 표를 왼손으로 옮겨 받아 다음 쪽으로 내민다', work: '정렬 · 두 손으로 표를 들여다보고 한 번 끄덕', ask: '손 멈춤 · 움츠렸다가 표를 든 손을 올린다', done: '건넴 · 몸을 뒤로 뺐다가 숙이며 표를 내민다', rest: '내려놓음 · 표를 가방에 넣고 팔짱, 챙을 내린다' };
export const MS_PER_DRAWING = 1000 / 12;

const SH_R = [140, 108], SH_L = [100, 108], L1 = 30, L2 = 26;
const dir = (a) => [Math.sin((a * Math.PI) / 180), Math.cos((a * Math.PI) / 180)];
const add = (p, v, s = 1) => [p[0] + v[0] * s, p[1] + v[1] * s];
const f = (n) => Math.round(n * 10) / 10;

// 자세 ──────────────────────────────
const NEUTRAL = { lean: 0, bob: 0, headTilt: 0, brimDy: 0, rA0: 6, rA1: 2, lA0: -6, lA1: -2, tRot: -6, eyes: 'dot', mouth: 'line', ticket: 'r' };
const P = {
  base: { ...NEUTRAL, rA0: 12, rA1: -61, tRot: -10 },
  work: { ...NEUTRAL, headTilt: 10, rA0: 5, rA1: -110, lA0: -5, lA1: 110, tRot: 6, eyes: 'down', mouth: 'line', ticket: 'both' },
  ask: { ...NEUTRAL, headTilt: -5, brimDy: -4, rA0: 100, rA1: 176, tRot: 4, eyes: 'open', mouth: 'o' },
  done: { ...NEUTRAL, lean: 8, rA0: 50, rA1: 82, tRot: 8, eyes: 'smile', mouth: 'smile' },
  listen: { ...NEUTRAL, headTilt: 9, brimDy: -5, rA0: 12, rA1: -61, tRot: -10, lA0: -150, lA1: 131, eyes: 'dot', mouth: 'line' },
  handoff: { ...NEUTRAL, lean: -2, headTilt: -6, lA0: -50, lA1: -82, tRot: -8, eyes: 'side', mouth: 'line', ticket: 'l' },
  rest: { ...NEUTRAL, lean: -4, brimDy: 9, rA0: 0, rA1: -95, lA0: 0, lA1: 95, eyes: 'hidden', mouth: 'flat', ticket: 'bag' },
};
export const HOLD = P;

// 끝남 5장(숙임 정점)은 온몸 틀 240 안에 들게 줄였다(12/13 검토: 숙임 11°·팔 54/86이면 내민 표가 오른쪽 끝에 닿음).
// 동작: [장 번호, 그 장의 자세(앞 자세에 덮어씀)]. 0장은 출발 자세. 장 사이는 천천히-빠르게-천천히로 채운다.
export const ACTIONS = {
  base: [[0, NEUTRAL], [2, { bob: 1.5, rA0: 3, rA1: 6 }], [5, { bob: 0, rA0: 16, rA1: -72, tRot: -14 }], [7, P.base], [8, { eyes: 'shut' }], [9, { eyes: 'dot' }]],
  work: [[0, P.base], [3, { headTilt: 12, rA0: 5, rA1: -104, lA0: -5, lA1: 104, ticket: 'both', tRot: 2 }], [5, { headTilt: 10, rA1: -110, lA1: 110, tRot: 6, eyes: 'down' }], [7, { headTilt: 15 }], [9, { headTilt: 10 }]],
  ask: [[0, P.base], [2, { bob: 2, headTilt: 3, rA0: 22, rA1: -36, eyes: 'shut' }], [5, { bob: -1, headTilt: -7, brimDy: -6, rA0: 104, rA1: 180, tRot: 0, eyes: 'open', mouth: 'o' }], [7, P.ask]],
  done: [[0, P.base], [2, { lean: -2, rA0: 20, rA1: -40, tRot: -16 }], [5, { lean: 9.5, rA0: 51, rA1: 83, tRot: 10, eyes: 'smile', mouth: 'smile' }], [8, P.done]],
  listen: [[0, P.base], [2, { bob: 1, headTilt: -2, lA0: -40, lA1: -30 }], [5, { bob: 0, headTilt: 11, brimDy: -6, lA0: -152, lA1: 128 }], [7, P.listen]],
  handoff: [[0, P.base], [3, { lA0: -5, lA1: 100, rA0: 10, rA1: -70 }], [4, { ticket: 'l', tRot: 4 }], [6, { lean: -4, headTilt: -8, lA0: -56, lA1: -88, rA0: 8, rA1: 4, tRot: -12, eyes: 'side' }], [8, P.handoff]],
  rest: [[0, P.base], [3, { rA0: -4, rA1: 10, tRot: -4 }], [4, { ticket: 'bag' }], [6, { rA0: 0, rA1: -50, lA0: 0, lA1: 50, eyes: 'shut' }], [8, { lean: -5, brimDy: 10, rA1: -97, lA1: 97, eyes: 'hidden', mouth: 'flat' }], [10, P.rest]],
};
// 원화(열쇠 장) 표시용
export const KEYS = Object.fromEntries(Object.entries(ACTIONS).map(([k, v]) => [k, v.map((x) => x[0])]));

const NUM = ['lean', 'bob', 'headTilt', 'brimDy', 'rA0', 'rA1', 'lA0', 'lA1', 'tRot'];
const ease = (t) => (t < 0.5 ? 2 * t * t : 1 - Math.pow(-2 * t + 2, 2) / 2);

export function drawings(action) {
  const keys = [];
  let cur = {};
  for (const [d, o] of ACTIONS[action]) { cur = { ...cur, ...o }; keys.push([d, { ...cur }]); }
  const out = [];
  const last = keys[keys.length - 1][0];
  for (let d = 0; d <= last; d++) {
    const i = keys.findIndex((k) => k[0] >= d);
    if (keys[i][0] === d) { out.push({ ...keys[i][1], key: true }); continue; }
    const [d0, a] = keys[i - 1], [d1, b] = keys[i];
    const t = ease((d - d0) / (d1 - d0));
    const p = { ...a, key: false };
    for (const n of NUM) p[n] = a[n] + (b[n] - a[n]) * t;
    out.push(p);
  }
  return out;
}

// 그리기 ──────────────────────────────
// k: 선 굵기 배율(작은 판은 굵게), boil: 선 일렁임 씨앗(없으면 고정)
// bust: 작은 판 m·s(상반신). 코트를 허리께 아랫단 선으로 닫아 그림 안에서 끝낸다(틀에 잘리지 않게, 12/13 사용자, DESIGN 「판과 형태」)
let bustN = 0;
// breath: 숨쉬기(일하는 중 되풀이, 12/13 사용자). 들이쉰 양(단위). 코트를 아래(240)를 축으로 늘려 윗부분이 오르고, 팔·머리가 그만큼 따라 오른다. 다리·발은 땅에 붙어 있다. 0이면 예전 그림과 같은 SVG
export function pen(pose, theme = 'light', { k = 1, boil = '', arms = true, bust = false, breath = 0 } = {}) {
  const p = typeof theme === 'object' ? theme : PAL[theme];
  // p.face·p.cap·p.badge가 있으면 얼굴 바탕·모자 면·배지 색을 그 값으로(앱 아이콘 틴트 판)
  const ink = p.ink, w = p.face ?? (p.dark ? '#1d2126' : p.bg), wash = p.wash;
  const capFill = p.cap ?? (p.dark ? '#2b3036' : ink), shade = p.dark ? '#000000' : ink;
  const S = (d, sw = 2.6) => `<path d="${d}" stroke="${ink}" stroke-width="${f(sw * k)}" stroke-linecap="round" stroke-linejoin="round" fill="none"/>`;
  const arm = (sh, a0, a1) => {
    const e = add(sh, dir(a0), L1), h = add(e, dir(a1), L2);
    const c = [2 * e[0] - (sh[0] + h[0]) / 2, 2 * e[1] - (sh[1] + h[1]) / 2];
    const m = add(h, dir(a1), 2.5);
    return { h, a1, svg: S(`M${sh[0]},${sh[1]} Q${f(c[0])},${f(c[1])} ${f(h[0])},${f(h[1])}`, 3) + `<ellipse cx="${f(m[0])}" cy="${f(m[1])}" rx="4" ry="5.2" transform="rotate(${f(-a1)} ${f(m[0])} ${f(m[1])})" fill="${w}" stroke="${ink}" stroke-width="${f(2.4 * k)}"/>` };
  };
  const R = arm(SH_R, pose.rA0, pose.rA1), L = arm(SH_L, pose.lA0, pose.lA1);
  let ticket = '', ticketBehindBag = '';
  if (pose.ticket === 'r') {
    const c = add(R.h, dir(R.a1), 7);
    // 객실 대기: 표 크기는 그대로 두고 중심만 두 손 사이로 옮긴다.
    if (pose.readMix) {
      for (let i = 0; i < 2; i++) c[i] += pose.readMix * ((L.h[i] + R.h[i]) / 2 - c[i]);
    }
    ticket = ticketShape(f(c[0] - 11), f(c[1] - 7.5), 22, 15, f(pose.tRot), ink, w, 2.4 * k);
  }
  if (pose.ticket === 'l') { const c = add(L.h, dir(L.a1), 7); ticket = ticketShape(f(c[0] - 11), f(c[1] - 7.5), 22, 15, f(pose.tRot), ink, w, 2.4 * k); }
  if (pose.ticket === 'both') { const c = [(R.h[0] + L.h[0]) / 2, (R.h[1] + L.h[1]) / 2 + 2]; ticket = ticketShape(f(c[0] - 13), f(c[1] - 9), 26, 18, f(pose.tRot), ink, w, 2.6 * k); }
  if (pose.ticket === 'bag') ticketBehindBag = ticketShape(132, 150, 14, 19, -8, ink, w, 2.2 * k);
  const coatD = 'M104,100 Q120,96 136,100 Q146,104 146,116 L154,236 Q120,244 86,236 L94,116 Q94,104 104,100 Z';
  const coat = `<path d="${coatD}" fill="${wash}" transform="translate(5 4)"/>${S(coatD, 3.2)}
    ${S('M112,100 L120,116 L128,100', 2.4)}${S('M102,104 L136,162', 2)}
    <circle cx="120" cy="134" r="${f(2.4 * Math.sqrt(k))}" fill="${ink}"/><circle cx="120" cy="152" r="${f(2.4 * Math.sqrt(k))}" fill="${ink}"/><circle cx="120" cy="170" r="${f(2.4 * Math.sqrt(k))}" fill="${ink}"/>${bust ? '' : `<circle cx="120" cy="188" r="${f(2.4 * Math.sqrt(k))}" fill="${ink}"/>`}`;
  const legs = pose.stride !== undefined ? [-1, 1].map(side => {
    const step = pose.stride * side, hip = 120 + side * 12;
    const foot = hip + step * 17, y = 282 - Math.max(0, step) * 10;
    return S(`M${hip},239 Q${hip + step * 15},260 ${foot},${y}`, 3) + S(`M${foot},${y} l${side * 10},0`, 5);
  }).join('') : `
    ${S('M108,240 L106,282', 3)}${S('M132,240 L134,282', 3)}
    <path d="M95,282 q9,-6 14,0 z" fill="${ink}" stroke="${ink}" stroke-width="3" stroke-linejoin="round"/><path d="M131,282 q9,-6 14,0 z" fill="${ink}" stroke="${ink}" stroke-width="3" stroke-linejoin="round"/>`;
  const bag = `${ticketBehindBag}<path d="M127,160 h21 v17 h-21 z" fill="${w}" stroke="${ink}" stroke-width="${f(2.6 * k)}" stroke-linejoin="round"/>${S('M127,165 h21', 1.6)}`;
  // 얼굴
  const eye = {
    dot: `<circle cx="113" cy="70" r="${f(2.3 * Math.sqrt(k))}" fill="${ink}"/><circle cx="127" cy="70" r="${f(2.3 * Math.sqrt(k))}" fill="${ink}"/>`,
    down: S('M110,72 q3,2 6,0', 2.4) + S('M124,72 q3,2 6,0', 2.4),
    open: `<circle cx="113" cy="68" r="4.2" fill="${w}" stroke="${ink}" stroke-width="${f(2.2 * k)}"/><circle cx="113" cy="68.6" r="1.9" fill="${ink}"/><circle cx="127" cy="68" r="4.2" fill="${w}" stroke="${ink}" stroke-width="${f(2.2 * k)}"/><circle cx="127" cy="68.6" r="1.9" fill="${ink}"/>`,
    smile: S('M109,71 q4,-4 8,0', 2.4) + S('M123,71 q4,-4 8,0', 2.4),
    side: `<circle cx="110" cy="70" r="${f(2.3 * Math.sqrt(k))}" fill="${ink}"/><circle cx="124" cy="70" r="${f(2.3 * Math.sqrt(k))}" fill="${ink}"/>`,
    shut: S('M110,70 h6', 2.4) + S('M124,70 h6', 2.4),
    hidden: '',
  }[pose.eyes];
  const mouth = { line: S('M115,89 h8', 2.2), o: `<ellipse cx="119" cy="89" rx="2.8" ry="3.4" fill="none" stroke="${ink}" stroke-width="${f(2.2 * k)}"/>`, smile: S('M114,88 q5,3.5 9,0', 2.2), flat: S('M114,90 h10', 2.4) }[pose.mouth];
  const head = `<path d="M106,50 Q104,94 120,96 Q136,94 134,50 Z" fill="${w}"/>${S('M106,50 Q104,94 120,96 Q136,94 134,50', 3)}
    ${eye}${S('M121,72 q4,7 -1,10', 2.2)}${mouth}
    <g transform="translate(0 ${f(pose.brimDy)})">
      <g ${p.dark ? `stroke="${ink}" stroke-width="${f(1.4 * k)}" stroke-linejoin="round"` : ''}>${cap({ cx: 121, top: 31, w: 46, h: 35, ink: capFill, paper: p.badge ?? (p.dark ? ink : w), sep: 1.5 })}</g>
      <path d="M106,64 Q120,68 136,64 L135,67 Q120,71 107,67 Z" fill="${shade}" opacity="${p.dark ? 0.55 : 0.3}"/>
    </g>`;
  const id = 'bust' + ++bustN;
  // 숨쉬기: 축(온몸은 코트 밑단 240, 상반신은 잘린 아랫단 186)에서 0, 어깨(100)에서 breath만큼 오른다. 상반신 아랫단 선은 틀에 붙어 움직이지 않는다.
  // breath 0이면 transform을 쓰지 않아 예전 SVG 그대로
  const axis = bust ? 186 : 240, lift = (y) => f((breath * (axis - y)) / (axis - 100));
  const rise = (svg, y) => (breath ? `<g transform="translate(0 ${-lift(y)})">${svg}</g>` : svg);
  const stretch = (svg) => (breath ? `<g transform="translate(0 ${axis}) scale(1 ${(1 + breath / (axis - 100)).toFixed(5)}) translate(0 ${-axis})">${svg}</g>` : svg);
  const body = breath ? coat : coat + legs;
  const torso = !bust ? stretch(body + bag) + (breath ? legs : '') : `<defs><clipPath id="${id}a"><path d="${BUST_CLIP}"/></clipPath><clipPath id="${id}b"><path d="${coatD}"/></clipPath></defs><g clip-path="url(#${id}a)">${stretch(`${body}<g transform="translate(0 -3)">${bag}</g>`)}</g><g clip-path="url(#${id}b)">${S(BUST_HEM, 3.2)}</g>`;
  const armsSvg = !arms ? '' : pose.ticket === 'both' ? L.svg + R.svg + ticket : pose.ticket === 'l' ? R.svg + L.svg + ticket : L.svg + ticket + R.svg;
  const fig = `<g transform="translate(0 ${f(pose.bob)}) rotate(${f(pose.lean)} 120 282)">${torso}${rise(armsSvg, 108)}${rise(`<g transform="rotate(${f(pose.headTilt)} 120 96)">${head}</g>`, 96)}</g>`;
  if (!boil && boil !== 0) return fig;
  // 선 떨림: 경로 좌표를 장마다 정해진 난수로 조금 흔든다(필터 없음, 어느 렌더러에서나 같음)
  const seedN = typeof boil === 'number' ? boil : Number(String(boil).replace(/\D/g, '')) || 0;
  let st = 0x9e3779b9 ^ (seedN * 2654435761);
  const rnd = () => { st |= 0; st = (st + 0x6d2b79f5) | 0; let t = Math.imul(st ^ (st >>> 15), 1 | st); t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t; return ((t ^ (t >>> 14)) >>> 0) / 4294967296; };
  const amp = 0.7;
  const jit = (str) => str.replace(/-?\d+(\.\d+)?/g, (m) => f(Number(m) + (rnd() - 0.5) * 2 * amp));
  return fig.replace(/ d="([^"]+)"/g, (_, d) => ` d="${/[Aa]/.test(d) ? d : jit(d)}"`).replace(/ (cx|cy)="([^"]+)"/g, (_, k2, v) => ` ${k2}="${jit(v)}"`);
}

export const boilFilters = (prefix, n = 3) => Array.from({ length: n }, (_, i) => `<filter id="${prefix}${i}" filterUnits="userSpaceOnUse" x="-10" y="-10" width="260" height="320" color-interpolation-filters="sRGB"><feTurbulence type="fractalNoise" baseFrequency="0.05" numOctaves="2" seed="${4 + i * 7}"/><feDisplacementMap in="SourceGraphic" scale="2" xChannelSelector="R" yChannelSelector="G"/></filter>`).join('');

// full: 온몸 판 l. bust: 작은 판 m·s, 모든 동작의 모든 장에서 팔·표가 들어가는 틀(9:8). head: 옛 머리 틀(쓰지 않음, 앱 아이콘은 자기 틀을 씀)
export const VIEW = { full: [0, 0, 240, 300], head: [70, 12, 100, 100], bust: [21, 19, 198, 176] };
const BUST_HEM = 'M78,178 Q120,194 162,178';
const BUST_CLIP = 'M0,0 H240 V178 H162 Q120,194 78,178 H0 Z';
