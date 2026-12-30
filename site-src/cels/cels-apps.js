/**
 * DeepSwarm hero simulator for <cels-player> (`createApp(scene, api)` contract).
 *
 *   Planner -> plan check -> parallel Flash lanes -> verify & merge gate
 *
 * Every springy value (lane count, readouts, seals, stamp) lives in one of the player's
 * 16 Blood WASM spring channels. `step()` returns false whenever nothing is running, so the
 * player stops scheduling frames at rest.
 *
 * Numbers are real: worker counts match internal/runner/spec.go, and cost per file is the
 * measured average of the 221-spec run ($0.50 / 221). Lanes are a drawing aid, so a lane can
 * carry several workers. The packets are the workers.
 */

export const SPRING = { POP: 0, SETTLE: 1, MORPH: 2, SNAP: 3, SWIFT: 4 };

const FONT = '"Plus Jakarta Sans", -apple-system, BlinkMacSystemFont, system-ui, sans-serif';
const MONO = '"JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, monospace';
const TAU = Math.PI * 2;

const C = {
  ground: "#0c0d0f",
  card: "#131518",
  cardHi: "#1b1e23",
  ivory: "#f3ede1",
  ash: "#b6afa1",
  brass: "#d4ad68",
  seal: "#c93b2b",
  sealInk: "#ffb4a9",
  pass: "#34d399",
  ink: "#0c0d0f",
};

const MODES = [
  { id: "normal", name: "Normal", lanes: 3, workers: 4 },
  { id: "turbo", name: "Turbo", lanes: 6, workers: 12 },
  { id: "insane", name: "Insane", lanes: 10, workers: 32 },
  { id: "army", name: "Army", lanes: 16, workers: 64 },
];
const MAX_LANES = 16;
const COST_PER_FILE = 0.5 / 221;

const CH = { LANES: 0, WORKERS: 1, SPEED: 2, COST: 3, SEAL: 4, CHECK: 5, STAMP: 6, BLOCK: 7, PLAN: 8, PRESS: 9 };

// Cycle beats, in seconds
const PLAN_OUT = 0.5;
const CHECK_IN = 0.95;
const SCAN = 0.55;
const FAN = 1.75;
const REST_AFTER = 2.3;
const CAUGHT = CHECK_IN + 0.36;
const BLOCKED_REST = CAUGHT + 0.8;
// The first painted frame matches the static poster, then motion picks up from there.
const POSTER_AT = FAN + 1.72;

const clamp = (v, lo, hi) => (v < lo ? lo : v > hi ? hi : v);
const lerp = (a, b, t) => a + (b - a) * t;
const ease = (t) => t * t * (3 - 2 * t);
const rand = (n) => {
  const s = Math.sin(n * 127.1 + 311.7) * 43758.5453;
  return s - Math.floor(s);
};
const bez = (a, b, c, d, t) => {
  const u = 1 - t;
  const p = u * u * u, q = 3 * u * u * t, r = 3 * u * t * t, s = t * t * t;
  return [p * a[0] + q * b[0] + r * c[0] + s * d[0], p * a[1] + q * b[1] + r * c[1] + s * d[1]];
};

const G = {
  rrect(ctx, x, y, w, h, r, fill, stroke, sw = 1) {
    ctx.beginPath();
    ctx.roundRect(x, y, w, h, Math.min(r, w / 2, h / 2));
    if (fill) { ctx.fillStyle = fill; ctx.fill(); }
    if (stroke) { ctx.strokeStyle = stroke; ctx.lineWidth = sw; ctx.stroke(); }
  },
  text(ctx, str, x, y, size, color, { weight = 600, align = "left", mono = false, maxW } = {}) {
    ctx.fillStyle = color;
    ctx.font = `${weight} ${size}px ${mono ? MONO : FONT}`;
    ctx.textAlign = align;
    ctx.textBaseline = "middle";
    if (maxW) ctx.fillText(str, x, y, maxW);
    else ctx.fillText(str, x, y);
  },
  line(ctx, pts, color, width) {
    ctx.beginPath();
    ctx.moveTo(pts[0][0], pts[0][1]);
    for (let i = 1; i < pts.length; i++) ctx.lineTo(pts[i][0], pts[i][1]);
    ctx.strokeStyle = color;
    ctx.lineWidth = width;
    ctx.lineCap = "round";
    ctx.lineJoin = "round";
    ctx.stroke();
  },
  tick(ctx, x, y, s, color, width = 1.8) {
    G.line(ctx, [[x - s, y], [x - s * 0.25, y + s * 0.7], [x + s, y - s * 0.75]], color, width);
  },
  cross(ctx, x, y, s, color, width = 1.8) {
    G.line(ctx, [[x - s, y - s], [x + s, y + s]], color, width);
    G.line(ctx, [[x + s, y - s], [x - s, y + s]], color, width);
  },
};

/** Two art-directed layouts of the same machine: left to right on desktop, top to bottom on phones. */
function layoutFor(w, h) {
  if (h > w) {
    return {
      portrait: true,
      stats: { y: 24, vy: 46, size: 19, xs: [16, 110, 214, 312], rule: 64 },
      planner: [16, 76, 160, 124],
      check: [224, 76, 160, 124],
      exit: [304, 200],
      lane: { a: 244, b: 398, mid: 200, span: 368, maxPitch: 58, fill: 0.74, maxBar: 34 },
      label: null,
      entry: [200, 419],
      torii: { x: 200, y: 439, s: 0.58 },
      gateLabel: { x: 250, y: 440, lines: ["Verify & merge"], align: "left" },
      status: { x: 16, y: 488, w: 368, size: 14.5, lh: 19 },
      seals: { x: 16, y: 520, w: 86, h: 48, gap: 8 },
      conflict: [16, 576, 312, 48],
      play: [336, 576, 48, 48],
      font: 14.5,
    };
  }
  return {
    portrait: false,
    stats: { y: 21, vy: 43, size: 20, xs: [18, 168, 340, 508], rule: 62 },
    planner: [16, 139, 118, 124],
    check: [160, 139, 122, 124],
    exit: [282, 201],
    lane: { a: 342, b: 508, mid: 206, span: 216, maxPitch: 42, fill: 0.7, maxBar: 26 },
    label: { x: 425, y: 82 },
    entry: [560, 201],
    torii: { x: 588, y: 190, s: 1 },
    gateLabel: { x: 588, y: 251, lines: ["Verify", "& merge"], align: "center" },
    status: { x: 18, y: 331, w: 606, size: 13.5, lh: 18 },
    seals: { x: 16, y: 349, w: 86, h: 40, gap: 6 },
    conflict: [396, 349, 172, 40],
    play: [580, 349, 44, 40],
    font: 13.5,
  };
}

/** One wave: every worker gets a lane, a start offset and its own finish time. */
function buildWave(mode) {
  const packets = [];
  let end = 0;
  for (let k = 0; k < mode.workers; k++) {
    const slot = Math.floor(k / mode.lanes);
    const delay = slot * 0.26 + rand(k + 1) * 0.24;
    const dur = 2.3 + rand(k + 101) * 0.85;
    packets.push({ lane: k % mode.lanes, delay, dur, sway: Math.cos(rand(k + 201) * TAU), side: rand(k + 301) - 0.5 });
    end = Math.max(end, delay + dur);
  }
  return { packets, end };
}

function heroSwarm(scene, api) {
  const W = scene.width, H = scene.height;
  const L = layoutFor(W, H);
  const still = api.reducedMotion;

  let mode = 1;
  let wave = buildWave(MODES[mode]);
  let prevLanes = MODES[mode].lanes;
  let t = POSTER_AT;
  let playing = !still;
  let conflict = false;
  // Autoplay climbs through the speeds, then rests on a merged Army wave.
  let tour = [];
  let replays = 0;
  let hover = "";
  let press = "";

  const doneAt = () => FAN + wave.end;
  const blocked = () => conflict && t >= CAUGHT;

  function springReadouts(zero) {
    const m = MODES[mode];
    api.set(CH.WORKERS, zero ? 0 : m.workers, SPRING.SNAP);
    api.set(CH.SPEED, zero ? 0 : m.workers, SPRING.SNAP);
    api.set(CH.COST, zero ? 0 : m.workers * COST_PER_FILE * 1000, SPRING.SNAP);
  }

  function jump(to) {
    t = to;
    if (t < doneAt()) api.snap(CH.STAMP, 0);
  }

  function selectMode(i) {
    prevLanes = Math.max(MODES[mode].lanes, MODES[i].lanes);
    mode = i;
    wave = buildWave(MODES[i]);
    conflict = false;
    api.set(CH.LANES, MODES[i].lanes, SPRING.POP);
    api.set(CH.SEAL, i, SPRING.MORPH);
    api.set(CH.BLOCK, 0, SPRING.SNAP);
    springReadouts(false);
  }

  function pickMode(i) {
    tour = [];
    replays = 2;
    selectMode(i);
    jump(still ? POSTER_AT : FAN - 0.28);
    api.kick(CH.CHECK, 5);
    playing = !still;
    sync();
    api.emit("mode", `${MODES[i].name} mode`, MODES[i].id);
  }

  function toggleConflict() {
    tour = [];
    replays = 1;
    if (conflict) {
      conflict = false;
      api.set(CH.BLOCK, 0, SPRING.SNAP);
      springReadouts(false);
      jump(still ? POSTER_AT : CHECK_IN);
    } else {
      conflict = true;
      if (still) {
        jump(BLOCKED_REST);
        api.set(CH.BLOCK, 1, SPRING.SNAP);
        springReadouts(true);
      } else {
        jump(PLAN_OUT - 0.1);
        api.kick(CH.PLAN, 5);
      }
    }
    playing = !still;
    sync();
    api.emit("conflict", conflict ? "Overlap injected" : "Overlap fixed", conflict);
  }

  function togglePlay() {
    if (still) {
      // No motion: step between the running wave and the merged result instead.
      const merged = t >= doneAt();
      jump(merged ? POSTER_AT : doneAt() + 0.1);
      api.set(CH.STAMP, merged ? 0 : 1, SPRING.SNAP);
      if (conflict) {
        conflict = false;
        api.set(CH.BLOCK, 0, SPRING.SNAP);
        springReadouts(false);
      }
    } else if (playing) {
      playing = false;
    } else {
      playing = true;
      if (conflict ? t >= BLOCKED_REST : t >= doneAt() + REST_AFTER) {
        replays = 0;
        if (conflict) api.set(CH.BLOCK, 0, SPRING.SNAP);
        jump(0);
      }
    }
    sync();
    api.emit("play", playing ? "Playing" : "Paused", playing, playing);
  }

  const sealRect = (i) => [L.seals.x + i * (L.seals.w + L.seals.gap), L.seals.y, L.seals.w, L.seals.h];
  const controls = () => [
    ...MODES.map((m, i) => ({
      id: m.id, rect: sealRect(i), pressed: mode === i,
      label: `${m.name}, ${m.workers} workers`, act: () => pickMode(i),
    })),
    { id: "conflict", rect: L.conflict, pressed: conflict, label: conflict ? "Fix the file overlap" : "Inject a file conflict", act: toggleConflict },
    {
      id: "play", rect: L.play, act: togglePlay,
      label: still ? (t >= doneAt() ? "Show the wave running" : "Show the merged result") : playing ? "Pause the simulator" : "Play the simulator",
    },
  ];
  const hit = (x, y) => controls().find(({ rect: r }) => x >= r[0] - 2 && x <= r[0] + r[2] + 2 && y >= r[1] - 4 && y <= r[1] + r[3] + 4);

  function sync() {
    api.syncControls(controls().map((c) => ({
      id: c.id, label: c.label, pressed: c.pressed,
      x: c.rect[0] + c.rect[2] / 2, y: c.rect[1] + c.rect[3] / 2, w: c.rect[2], h: c.rect[3],
      onActivate: c.act,
    })));
  }

  function boot() {
    mode = 1;
    wave = buildWave(MODES[mode]);
    prevLanes = MODES[mode].lanes;
    t = POSTER_AT;
    playing = !still;
    conflict = false;
    tour = [2, 3, 0, 1, 2, 3];
    replays = 0;
    hover = press = "";
    api.snap(CH.LANES, MODES[mode].lanes);
    api.snap(CH.WORKERS, MODES[mode].workers);
    api.snap(CH.SPEED, MODES[mode].workers);
    api.snap(CH.COST, MODES[mode].workers * COST_PER_FILE * 1000);
    api.snap(CH.SEAL, mode);
    for (const c of [CH.CHECK, CH.STAMP, CH.BLOCK, CH.PLAN, CH.PRESS]) api.snap(c, 0);
    sync();
  }
  boot();

  // Repaint once webfonts land, so a resting frame never keeps fallback glyphs.
  const fonts = globalThis.document?.fonts;
  if (fonts?.load) {
    Promise.all([fonts.load('700 14px "Plus Jakarta Sans"'), fonts.load('600 20px "JetBrains Mono"')]).then(() => api.wake(), () => {});
  }

  // ---- Geometry ----
  const along = (u, c) => (L.portrait ? [c, lerp(L.lane.a, L.lane.b, u)] : [lerp(L.lane.a, L.lane.b, u), c]);

  function lanes() {
    const n = Math.max(1, api.ch(CH.LANES));
    const pitch = Math.min(L.lane.maxPitch, L.lane.span / n);
    const out = [];
    const count = Math.min(MAX_LANES, Math.max(MODES[mode].lanes, prevLanes));
    for (let i = 0; i < count; i++) {
      const vis = clamp(n - i, 0, 1);
      if (vis <= 0.01) continue;
      const c = L.lane.mid + (i - (n - 1) / 2) * pitch;
      const start = along(0, c), end = along(1, c);
      const entry = L.portrait ? [L.entry[0] + (c - L.lane.mid) * 0.13, L.entry[1]] : [L.entry[0], L.entry[1] + (c - L.lane.mid) * 0.26];
      const mid = (p, q) => (L.portrait
        ? [[p[0], lerp(p[1], q[1], 0.55)], [q[0], lerp(p[1], q[1], 0.45)]]
        : [[lerp(p[0], q[0], 0.55), p[1]], [lerp(p[0], q[0], 0.45), q[1]]]);
      out[i] = { vis, c, bar: Math.min(L.lane.maxBar, pitch * L.lane.fill), start, end, entry, fan: mid(L.exit, start), join: mid(end, entry) };
    }
    return out;
  }

  function pointAt(ln, p, q) {
    if (q < 0.16) return bez(L.exit, ln.fan[0], ln.fan[1], ln.start, ease(q / 0.16));
    if (q < 0.86) {
      const x = (q - 0.16) / 0.7;
      const u = x + 0.055 * Math.sin(x * TAU) * p.sway;
      const drift = p.side * ln.bar * 0.5 * Math.sin(x * Math.PI);
      return along(u, ln.c + drift);
    }
    return bez(ln.end, ln.join[0], ln.join[1], ln.entry, ease((q - 0.86) / 0.14));
  }

  // ---- Painting ----
  function drawGround(ctx) {
    ctx.fillStyle = C.ground;
    ctx.fillRect(0, 0, W, H);
    const [gx, gy] = L.portrait ? [W * 0.3, 140] : [80, 200];
    const glow = ctx.createRadialGradient(gx, gy, 8, gx, gy, 260);
    glow.addColorStop(0, "rgba(212,173,104,0.10)");
    glow.addColorStop(1, "rgba(212,173,104,0)");
    ctx.fillStyle = glow;
    ctx.fillRect(0, 0, W, H);
    // Washi fibres
    ctx.lineCap = "round";
    ctx.lineWidth = 0.8;
    for (let i = 0; i < 46; i++) {
      const x = rand(i + 11) * W, y = rand(i + 57) * H, a = rand(i + 91) * TAU, len = 8 + rand(i + 131) * 20;
      ctx.strokeStyle = `rgba(243,237,225,${(0.018 + rand(i + 171) * 0.026).toFixed(3)})`;
      ctx.beginPath();
      ctx.moveTo(x, y);
      ctx.quadraticCurveTo(x + Math.cos(a) * len * 0.5 + 3, y + Math.sin(a) * len * 0.5 - 3, x + Math.cos(a) * len, y + Math.sin(a) * len);
      ctx.stroke();
    }
  }

  function drawStats(ctx) {
    const merged = conflict ? 0 : wave.packets.filter((p) => t >= FAN + p.delay + p.dur).length;
    const total = MODES[mode].workers;
    const cells = [
      ["Workers", String(Math.round(api.ch(CH.WORKERS))), C.ivory],
      ["Max speedup", `${Math.round(api.ch(CH.SPEED))}×`, C.brass],
      ["Est. cost", `$${Math.max(0, api.ch(CH.COST) / 1000).toFixed(3)}`, C.brass],
      ["Merged", `${merged}/${total}`, merged === total ? C.pass : C.ivory],
    ];
    cells.forEach(([label, value, color], i) => {
      G.text(ctx, label, L.stats.xs[i], L.stats.y, 12, C.ash, { weight: 500 });
      G.text(ctx, value, L.stats.xs[i], L.stats.vy, L.stats.size, color, { weight: 600, mono: true });
    });
    ctx.fillStyle = "rgba(243,237,225,0.10)";
    ctx.fillRect(16, L.stats.rule, W - 32, 1);
  }

  function drawCard(ctx, [x, y, w, h], edge) {
    const g = ctx.createLinearGradient(0, y, 0, y + h);
    g.addColorStop(0, C.cardHi);
    g.addColorStop(1, C.card);
    G.rrect(ctx, x, y, w, h, 10, g, edge, 1.2);
    ctx.fillStyle = "rgba(255,255,255,0.09)";
    ctx.fillRect(x + 10, y + 1, w - 20, 1);
  }

  function drawPlanner(ctx) {
    const [x, y, w, h] = L.planner;
    const pop = 1 + api.ch(CH.PLAN) * 0.05;
    ctx.save();
    ctx.translate(x + w / 2, y + h / 2);
    ctx.scale(pop, pop);
    ctx.translate(-(x + w / 2), -(y + h / 2));
    drawCard(ctx, L.planner, "rgba(212,173,104,0.42)");
    // Enso: one tapered brush stroke, redrawn while the plan is being written
    const cx = x + w / 2, cy = y + 40, r = 20;
    const sweep = t < PLAN_OUT ? 0.12 + 0.88 * ease(clamp(t / PLAN_OUT, 0, 1)) : 1;
    const n = 44;
    ctx.strokeStyle = C.ivory;
    ctx.lineCap = "round";
    for (let i = 0; i < n * sweep; i++) {
      const u = i / n;
      ctx.lineWidth = lerp(6.6, 1.3, Math.pow(u, 0.8));
      ctx.beginPath();
      ctx.arc(cx, cy, r + Math.sin(u * 5) * 0.7, -1.15 + u * 5.75, -1.15 + (u + 1.4 / n) * 5.75);
      ctx.stroke();
    }
    ctx.fillStyle = C.brass;
    ctx.beginPath();
    ctx.arc(cx, cy, 4.6, 0, TAU);
    ctx.fill();
    G.text(ctx, "Planner", cx, y + h - 40, 14, C.ivory, { weight: 700, align: "center" });
    G.text(ctx, "Claude, Codex, AGY", cx, y + h - 20, 11.5, C.ash, { weight: 500, align: "center", maxW: w - 10 });
    ctx.restore();
  }

  function drawCheck(ctx) {
    const [x, y, w, h] = L.check;
    const scan = clamp((t - CHECK_IN) / SCAN, 0, 1);
    const bad = blocked();
    const passed = !conflict && scan >= 1;
    const pop = 1 + api.ch(CH.CHECK) * 0.05;
    ctx.save();
    ctx.translate(x + w / 2, y + h / 2);
    ctx.scale(pop, pop);
    ctx.translate(-(x + w / 2), -(y + h / 2));
    drawCard(ctx, L.check, bad ? C.seal : passed ? "rgba(52,211,153,0.55)" : "rgba(243,237,225,0.22)");
    const rows = 5, top = y + 17, gap = 11.4;
    for (let r = 0; r < rows; r++) {
      const ry = top + r * gap;
      const clash = bad && (r === 2 || r === 3);
      const seen = conflict ? scan * rows > r + 0.5 && r < 2 : scan * rows > r + 0.5;
      const bw = (w - 52) * (0.62 + 0.38 * rand(r + 5));
      G.rrect(ctx, x + 14, ry - 2.5, bw, 5, 2.5, clash ? C.seal : seen ? "rgba(243,237,225,0.62)" : "rgba(243,237,225,0.24)");
      if (clash) G.cross(ctx, x + w - 19, ry, 3, C.sealInk, 1.8);
      else if (seen) G.tick(ctx, x + w - 19, ry, 4, C.pass, 1.8);
    }
    if (scan > 0 && scan < 1 && !bad) {
      ctx.fillStyle = C.brass;
      ctx.fillRect(x + 8, top - 7 + scan * (rows * gap + 2), w - 16, 1.5);
    }
    G.text(ctx, "Plan check", x + w / 2, y + h - 40, 14, C.ivory, { weight: 700, align: "center" });
    G.text(ctx, bad ? "Blocked" : "Bloodlang", x + w / 2, y + h - 20, 11.5, bad ? C.sealInk : C.ash, { weight: bad ? 700 : 500, align: "center" });
    ctx.restore();
  }

  function drawPlanWire(ctx) {
    const a = [L.planner[0] + L.planner[2], L.planner[1] + L.planner[3] / 2];
    const b = [L.check[0], L.check[1] + L.check[3] / 2];
    G.line(ctx, [a, b], "rgba(243,237,225,0.26)", 1.4);
    if (t >= PLAN_OUT && t <= CHECK_IN) {
      const u = ease((t - PLAN_OUT) / (CHECK_IN - PLAN_OUT));
      const px = lerp(a[0] - 4, b[0] + 4, u), py = a[1];
      G.rrect(ctx, px - 7, py - 9, 14, 18, 2.5, C.ivory);
      for (let k = 0; k < 3; k++) {
        ctx.fillStyle = C.ink;
        ctx.fillRect(px - 4, py - 4.5 + k * 4, k === 2 ? 5 : 8, 1.3);
      }
    }
  }

  function strokeBez(ctx, p0, cp, p1, color, width) {
    ctx.beginPath();
    ctx.moveTo(p0[0], p0[1]);
    ctx.bezierCurveTo(cp[0][0], cp[0][1], cp[1][0], cp[1][1], p1[0], p1[1]);
    ctx.strokeStyle = color;
    ctx.lineWidth = width;
    ctx.stroke();
  }

  function drawLanes(ctx, geo) {
    const m = MODES[mode];
    const total = new Array(MAX_LANES).fill(0), done = new Array(MAX_LANES).fill(0);
    for (const p of wave.packets) {
      total[p.lane]++;
      done[p.lane] += clamp(((t - FAN - p.delay) / p.dur - 0.84) / 0.16, 0, 1);
    }
    const block = clamp(api.ch(CH.BLOCK), 0, 1);
    geo.forEach((ln, i) => {
      const lit = !conflict && t >= FAN && i < m.lanes ? 1 : 0;
      const frac = conflict || !total[i] ? 0 : done[i] / total[i];
      const clash = block > 0.02 && (i === 1 || i === 2);
      ctx.save();
      ctx.globalAlpha = ln.vis * (block > 0.02 && !clash ? lerp(1, 0.45, block) : 1);
      const wire = lit ? "rgba(212,173,104,0.34)" : "rgba(243,237,225,0.15)";
      if (!clash) strokeBez(ctx, L.exit, ln.fan, ln.start, wire, 1.1);
      strokeBez(ctx, ln.end, ln.join, ln.entry, frac > 0 ? `rgba(52,211,153,${(0.2 + 0.4 * frac).toFixed(3)})` : wire, 1.1);
      const [x0, y0] = ln.start, [x1, y1] = ln.end;
      const r = L.portrait ? [x0 - ln.bar / 2, y0, ln.bar, y1 - y0] : [x0, y0 - ln.bar / 2, x1 - x0, ln.bar];
      G.rrect(ctx, ...r, Math.min(7, ln.bar / 2), C.card, clash ? C.seal : "rgba(243,237,225,0.20)", clash ? 1.8 : 1);
      if (frac > 0) {
        ctx.globalAlpha *= frac;
        G.rrect(ctx, ...r, Math.min(7, ln.bar / 2), "rgba(52,211,153,0.17)", "rgba(52,211,153,0.62)", 1.1);
        if (frac > 0.99) {
          const [tx, ty] = along(L.portrait ? 0.93 : 0.94, ln.c);
          G.tick(ctx, tx, ty, clamp(ln.bar * 0.26, 2.6, 5), C.pass, ln.bar < 14 ? 1.5 : 2);
        }
      }
      ctx.restore();
    });
    if (block > 0.02 && geo[1] && geo[2]) {
      // The overlap: two lanes claim the same folder, so nothing leaves the check.
      const a = along(0.5, geo[1].c), b = along(0.5, geo[2].c);
      ctx.save();
      ctx.globalAlpha = block;
      G.line(ctx, [a, b], C.seal, 2);
      const mx = (a[0] + b[0]) / 2, my = (a[1] + b[1]) / 2;
      ctx.translate(mx, my);
      ctx.scale(0.7 + 0.3 * api.ch(CH.BLOCK), 0.7 + 0.3 * api.ch(CH.BLOCK));
      ctx.fillStyle = C.seal;
      ctx.beginPath();
      ctx.arc(0, 0, 11, 0, TAU);
      ctx.fill();
      G.cross(ctx, 0, 0, 4, "#ffffff", 2.4);
      ctx.restore();
    }
    if (L.label) G.text(ctx, "Flash workers", L.label.x, L.label.y, 12, C.ash, { weight: 500, align: "center" });
  }

  function drawPackets(ctx, geo) {
    if (conflict || t < FAN) return;
    const m = MODES[mode];
    const r = m.workers >= 64 ? 2.9 : m.workers >= 32 ? 3.5 : 4.4;
    for (const p of wave.packets) {
      const ln = geo[p.lane];
      const q = (t - FAN - p.delay) / p.dur;
      if (!ln || q <= 0 || q >= 1) continue;
      const verified = q > 0.87;
      const color = verified ? C.pass : C.brass;
      const [x, y] = pointAt(ln, p, q);
      ctx.save();
      ctx.globalAlpha = ln.vis;
      // Tail
      for (let k = 6; k >= 1; k--) {
        const [tx, ty] = pointAt(ln, p, Math.max(0, q - k * 0.013));
        ctx.globalAlpha = ln.vis * 0.42 * (1 - k / 7);
        ctx.fillStyle = color;
        ctx.beginPath();
        ctx.arc(tx, ty, r * (1 - k * 0.09), 0, TAU);
        ctx.fill();
      }
      ctx.globalAlpha = ln.vis * 0.2;
      ctx.beginPath();
      ctx.arc(x, y, r * 2.5, 0, TAU);
      ctx.fill();
      ctx.globalAlpha = ln.vis;
      ctx.beginPath();
      ctx.arc(x, y, r, 0, TAU);
      ctx.fill();
      ctx.fillStyle = "#fffaf0";
      ctx.beginPath();
      ctx.arc(x, y, r * 0.45, 0, TAU);
      ctx.fill();
      ctx.restore();
    }
  }

  function drawGate(ctx) {
    const { x, y, s } = L.torii;
    ctx.save();
    ctx.translate(x, y);
    ctx.scale(s, s);
    if (blocked()) ctx.globalAlpha = 0.45;
    ctx.fillStyle = C.seal;
    // Torii: two raked posts, a tie beam and an upswept lintel
    for (const d of [-1, 1]) {
      ctx.beginPath();
      ctx.moveTo(d * 17, -30);
      ctx.lineTo(d * 23, -30);
      ctx.lineTo(d * 27, 42);
      ctx.lineTo(d * 19.5, 42);
      ctx.closePath();
      ctx.fill();
    }
    ctx.fillRect(-29, -20, 58, 5.5);
    ctx.beginPath();
    ctx.moveTo(-39, -43);
    ctx.quadraticCurveTo(0, -35, 39, -43);
    ctx.lineTo(36, -32);
    ctx.quadraticCurveTo(0, -27, -36, -32);
    ctx.closePath();
    ctx.fill();
    ctx.restore();
    const gl = L.gateLabel;
    gl.lines.forEach((line, i) => G.text(ctx, line, gl.x, gl.y + i * 16, L.portrait ? 14 : 12.5, C.ivory, { weight: 600, align: gl.align }));

    const stamp = api.ch(CH.STAMP);
    if (stamp > 0.02) {
      ctx.save();
      ctx.translate(x, y + 12 * s);
      ctx.rotate(-0.07);
      const k = s * (1.5 - 0.5 * stamp);
      ctx.scale(k, k);
      ctx.globalAlpha = clamp(stamp, 0, 1);
      G.rrect(ctx, -19, -19, 38, 38, 5, "#0d3b2c", C.pass, 2);
      G.tick(ctx, 0, 0.5, 9.5, C.pass, 4);
      ctx.restore();
    }
  }

  function statusLine() {
    const n = MODES[mode].workers;
    if (blocked()) return ["bad", "Blocked: src/auth/ overlaps src/auth/login.go. $0.00 spent."];
    if (t < CHECK_IN) return ["run", "Your best model writes the plan once."];
    if (t < FAN || conflict) return ["run", "Checking that every file has one owner."];
    if (t < doneAt()) return ["run", `${n} files building at the same time.`];
    return ["good", `${n} files merged. One at a time, you'd be on file 2.`];
  }

  function drawStatus(ctx) {
    const [kind, msg] = statusLine();
    const s = L.status;
    ctx.font = `600 ${s.size}px ${FONT}`;
    const words = msg.split(" ");
    const out = [""];
    for (const word of words) {
      const next = out[out.length - 1] ? `${out[out.length - 1]} ${word}` : word;
      if (ctx.measureText(next).width > s.w - 22 && out[out.length - 1]) out.push(word);
      else out[out.length - 1] = next;
    }
    const top = s.y - ((out.length - 1) * s.lh) / 2;
    const ix = s.x + 5;
    if (kind === "bad") G.cross(ctx, ix, top, 4, C.sealInk, 2.2);
    else if (kind === "good") G.tick(ctx, ix, top, 5.5, C.pass, 2.2);
    else {
      ctx.fillStyle = C.brass;
      ctx.beginPath();
      ctx.arc(ix, top, 3.6, 0, TAU);
      ctx.fill();
    }
    out.forEach((line, i) => G.text(ctx, line, s.x + 20, top + i * s.lh, s.size, kind === "bad" ? C.sealInk : C.ivory, { weight: 600 }));
  }

  function drawButton(ctx, id, [x, y, w, h], paint) {
    const k = press === id ? 1 - 0.035 * clamp(api.ch(CH.PRESS), 0, 1.2) : 1;
    ctx.save();
    ctx.translate(x + w / 2, y + h / 2);
    ctx.scale(k, k);
    ctx.translate(-w / 2, -h / 2);
    paint(w, h, hover === id);
    ctx.restore();
  }

  function drawControls(ctx) {
    const face = (w, h, hot, tint, edge) => {
      const g = ctx.createLinearGradient(0, 0, 0, h);
      g.addColorStop(0, tint?.[0] || "#24282f");
      g.addColorStop(1, tint?.[1] || "#171a1f");
      G.rrect(ctx, 0, 0, w, h, 8, g, hot ? "rgba(243,237,225,0.62)" : edge || "rgba(243,237,225,0.28)", 1.1);
    };
    MODES.forEach((m, i) => drawButton(ctx, m.id, sealRect(i), (w, h, hot) => face(w, h, hot)));
    // The active seal glides between speeds on its own spring channel
    const pos = clamp(api.ch(CH.SEAL), -0.1, 3.1);
    drawButton(ctx, MODES[mode].id, [L.seals.x + pos * (L.seals.w + L.seals.gap), L.seals.y, L.seals.w, L.seals.h], (w, h) => {
      G.rrect(ctx, 0, 0, w, h, 8, C.ivory);
      ctx.fillStyle = "rgba(12,13,15,0.22)";
      ctx.fillRect(8, h - 2, w - 16, 1.4);
    });
    MODES.forEach((m, i) => drawButton(ctx, m.id, sealRect(i), (w, h) => {
      const on = Math.abs(pos - i) < 0.5;
      G.text(ctx, m.name, w / 2, h / 2 + 0.5, L.font, on ? C.ink : C.ivory, { weight: 700, align: "center" });
    }));
    drawButton(ctx, "conflict", L.conflict, (w, h, hot) => {
      face(w, h, hot, conflict ? ["#17473a", "#0f3128"] : ["#4a211c", "#331612"], conflict ? "rgba(52,211,153,0.6)" : "rgba(226,96,79,0.62)");
      G.text(ctx, conflict ? "Fix overlap" : "Inject conflict", w / 2, h / 2 + 0.5, L.font, conflict ? "#c9f7e4" : "#ffd7d1", { weight: 700, align: "center" });
    });
    drawButton(ctx, "play", L.play, (w, h, hot) => {
      face(w, h, hot);
      ctx.fillStyle = C.ivory;
      const cx = w / 2, cy = h / 2;
      if (playing) {
        ctx.fillRect(cx - 5.5, cy - 6.5, 4, 13);
        ctx.fillRect(cx + 1.5, cy - 6.5, 4, 13);
      } else {
        ctx.beginPath();
        ctx.moveTo(cx - 4.5, cy - 7);
        ctx.lineTo(cx + 7, cy);
        ctx.lineTo(cx - 4.5, cy + 7);
        ctx.closePath();
        ctx.fill();
      }
    });
  }

  return {
    step(dt) {
      if (!playing) return false;
      const before = t;
      t += dt / 1000;
      const crossed = (at) => before < at && t >= at;
      if (crossed(PLAN_OUT)) api.kick(CH.PLAN, 5);
      if (conflict) {
        if (crossed(CAUGHT)) {
          api.set(CH.BLOCK, 1, SPRING.POP);
          api.kick(CH.CHECK, 7);
          springReadouts(true);
        }
        if (t >= BLOCKED_REST) {
          t = BLOCKED_REST;
          playing = false;
          sync();
        }
        return playing;
      }
      if (crossed(CHECK_IN + SCAN)) api.kick(CH.CHECK, 6);
      if (crossed(doneAt())) api.set(CH.STAMP, 1, SPRING.POP);
      if (t >= doneAt() + REST_AFTER) {
        if (tour.length) {
          selectMode(tour.shift());
          jump(0);
          sync();
        } else if (replays > 0) {
          replays--;
          jump(0);
        } else {
          t = doneAt() + REST_AFTER;
          playing = false;
          sync();
        }
      }
      return playing;
    },
    draw(ctx) {
      const geo = lanes();
      drawGround(ctx);
      drawStats(ctx);
      drawPlanWire(ctx);
      drawLanes(ctx, geo);
      drawPackets(ctx, geo);
      drawGate(ctx);
      drawPlanner(ctx);
      drawCheck(ctx);
      drawStatus(ctx);
      drawControls(ctx);
    },
    onMove(x, y) {
      const c = hit(x, y);
      hover = c?.id || "";
      api.setCursor(c ? "pointer" : "default");
    },
    onDown(x, y) {
      press = hit(x, y)?.id || "";
      if (press) api.set(CH.PRESS, 1, SPRING.SWIFT);
      return false; // never capture, so a swipe still scrolls the page
    },
    onUp(x, y, _vx, _vy, ev) {
      const c = hit(x, y);
      if (c && c.id === press) c.act();
      api.set(CH.PRESS, 0, SPRING.SWIFT);
      if (ev?.pointerType === "touch") hover = "";
    },
    onCancel() {
      hover = "";
      api.set(CH.PRESS, 0, SPRING.SWIFT);
    },
    reset: boot,
  };
}

const REGISTRY = { "deepswarm-hero": heroSwarm };

export function createApp(scene, api) {
  const factory = REGISTRY[scene.app?.type];
  if (!factory) throw new Error(`Unknown DeepSwarm Cels app: ${scene.app?.type || scene.id}`);
  return factory(scene, api);
}
