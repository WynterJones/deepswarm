// @rabbitui/host v0.1.0 — Dual-Plane 2.5D Bloodlang Wasm + Single-Device WebGPU + matrix3d Semantic DOM Engine

// ── abi.mjs ──
// Negotiated SpatialGroup ABI v1 — shared byte-for-byte with pkg/rabbit_core/src/abi.blood & WGSL.

export const SPATIAL_ABI_VERSION = 1;
export const SPATIAL_GROUP_WORDS = 16;
export const SPATIAL_GROUP_BYTES = 64;

export const FLAG_VISIBLE = 1;
export const FLAG_INTERACTIVE = 2;
export const FLAG_ELEVATED = 4;
export const FLAG_RECEDED = 8;
export const FLAG_MODAL = 16;
export const FLAG_FOCUS_FLAT = 32;
export const FLAG_CONFIRM_GUARD = 64;
export const FLAG_NO_SQUISH = 128;

export const MAT_OBSIDIAN_CARD = 1;
export const MAT_ARCHIVAL_PAPER = 2;
export const MAT_FROSTED_GLASS = 3;
export const MAT_TACTILE_ACCENT = 4;
export const MAT_SUBTLE_WELL = 5;
export const MAT_ELEVATED_SHEET = 6;

export const ROLE_GROUP = 0;
export const ROLE_BUTTON = 1;
export const ROLE_CARD = 2;
export const ROLE_ROW = 3;
export const ROLE_DIALOG = 4;
export const ROLE_INPUT = 5;
export const ROLE_TABLE = 6;
export const ROLE_TAB = 7;
export const ROLE_TOAST = 8;
export const ROLE_FAB = 9;

export const WAKEUP_IDLE = 0;
export const WAKEUP_AT = 1;
export const WAKEUP_NOW = 2;

export const THEME_OBSIDIAN = 0;
export const THEME_ARCHIVAL_PAPER = 1;

/**
 * Decodes `count` 64-byte SpatialGroup records from Wasm linear memory.
 * Always pass a freshly acquired `wasmExports.memory.buffer` AFTER all `blood_alloc` calls complete.
 */
export function decodeSpatialPlane(memoryBuffer, byteOffset, groupCount) {
  const out = new Array(groupCount);
  const dv = new DataView(memoryBuffer, byteOffset, groupCount * SPATIAL_GROUP_BYTES);
  for (let i = 0; i < groupCount; i++) {
    const base = i * SPATIAL_GROUP_BYTES;
    const packedFlagsMat = dv.getUint32(base + 8, true);
    const packedBandRole = dv.getUint32(base + 12, true);
    out[i] = {
      groupId: dv.getUint32(base + 0, true),
      parentId: dv.getUint32(base + 4, true),
      flags: packedFlagsMat & 0xffff,
      material: (packedFlagsMat >>> 16) & 0xffff,
      band: packedBandRole & 0xffff,
      role: (packedBandRole >>> 16) & 0xffff,
      x: dv.getFloat32(base + 16, true),
      y: dv.getFloat32(base + 20, true),
      w: dv.getFloat32(base + 24, true),
      h: dv.getFloat32(base + 28, true),
      z: dv.getFloat32(base + 32, true),
      tiltX: dv.getFloat32(base + 36, true),
      tiltY: dv.getFloat32(base + 40, true),
      scale: dv.getFloat32(base + 44, true),
      squish: [
        dv.getFloat32(base + 48, true),
        dv.getFloat32(base + 52, true),
        dv.getFloat32(base + 56, true),
        dv.getFloat32(base + 60, true),
      ],
    };
  }
  return out;
}

/**
 * Computes a column-major CSS `matrix3d(...)` matching the WebGPU 2.5D vertex projection
 * so the semantic DOM content plane stays locked to its underlying GPU card within < 0.1px.
 */
export function computeMatrix3d(z, tiltXDeg, tiltYDeg, scale, perspectivePx = 1100) {
  const flat =
    Math.abs(z) < 0.02 &&
    Math.abs(tiltXDeg) < 0.01 &&
    Math.abs(tiltYDeg) < 0.01 &&
    Math.abs(scale - 1) < 0.0005;
  if (flat) return "none";

  const rx = (tiltXDeg * Math.PI) / 180;
  const ry = (tiltYDeg * Math.PI) / 180;
  const cx = Math.cos(rx);
  const sx = Math.sin(rx);
  const cy = Math.cos(ry);
  const sy = Math.sin(ry);
  const s = scale;
  const p = perspectivePx > 100 ? -1 / perspectivePx : 0;

  // R_y(ry) * R_x(rx) * S(s) with perspective -1/d on column 3 and translateZ(z)
  const m00 = cy * s;
  const m01 = 0;
  const m02 = -sy * s;
  const m03 = m02 * p;

  const m10 = sy * sx * s;
  const m11 = cx * s;
  const m12 = cy * sx * s;
  const m13 = m12 * p;

  const m20 = sy * cx * s;
  const m21 = -sx * s;
  const m22 = cy * cx * s;
  const m23 = m22 * p;

  const m30 = 0;
  const m31 = 0;
  const m32 = z;
  const m33 = 1 + z * p;

  return `matrix3d(${m00.toFixed(6)},${m01.toFixed(6)},${m02.toFixed(6)},${m03.toFixed(8)},${m10.toFixed(6)},${m11.toFixed(6)},${m12.toFixed(6)},${m13.toFixed(8)},${m20.toFixed(6)},${m21.toFixed(6)},${m22.toFixed(6)},${m23.toFixed(8)},${m30},${m31},${m32.toFixed(3)},${m33.toFixed(6)})`;
}

// ── gpu.mjs ──
// Single-Device WebGPU 2.5D Spatial Stage with state-preserving `device.lost` recovery.

export const STAGE_BLEED_PX = 40;

// Host-shareable 64-byte SpatialGroup struct (16 x 32-bit fields, zero u16 WGSL hazard).
export const RABBIT_25D_WGSL = /* wgsl */ `
struct Globals {
  viewport: vec2<f32>,
  light_xy: vec2<f32>,
  dpr: f32,
  theme_id: u32,
  bleed_x: f32,
  bleed_y: f32,
};

struct SpatialGroup {
  group_id: u32,
  parent_id: u32,
  flags_mat: u32,
  band_role: u32,
  rect: vec4<f32>,
  pose: vec4<f32>,    // x=z, y=tilt_x_deg, z=tilt_y_deg, w=scale
  squish: vec4<f32>,  // tl, tr, br, bl soft-body compression
};

@group(0) @binding(0) var<uniform> globals: Globals;
@group(0) @binding(1) var<storage, read> groups: array<SpatialGroup>;

struct VsOut {
  @builtin(position) pos: vec4<f32>,
  @location(0) local_px: vec2<f32>,
  @location(1) size_px: vec2<f32>,
  @location(2) @interpolate(flat) flags_mat: u32,
  @location(3) pose: vec4<f32>,
  @location(4) squish: vec4<f32>,
  @location(5) world_px: vec2<f32>,
};

@vertex
fn vs_main(@builtin(vertex_index) vid: u32, @builtin(instance_index) iid: u32) -> VsOut {
  let g = groups[iid];
  let corners = array<vec2<f32>, 6>(
    vec2<f32>(0.0, 0.0), vec2<f32>(1.0, 0.0), vec2<f32>(1.0, 1.0),
    vec2<f32>(0.0, 0.0), vec2<f32>(1.0, 1.0), vec2<f32>(0.0, 1.0)
  );
  let uv = corners[vid];
  let margin = 36.0;
  let base_xy = g.rect.xy + vec2<f32>(globals.bleed_x, globals.bleed_y);
  let expanded_pos = base_xy - vec2<f32>(margin, margin);
  let expanded_size = g.rect.zw + vec2<f32>(margin * 2.0, margin * 2.0);

  let center = base_xy + g.rect.zw * 0.5;
  let raw_pt = expanded_pos + uv * expanded_size;
  // Lock resting quad 1:1 with semantic DOM box (transform: none at rest); g.pose.w carries press/drag/recede scale.
  let scaled_pt = center + (raw_pt - center) * g.pose.w;

  let ndc_x = (scaled_pt.x / max(globals.viewport.x, 1.0)) * 2.0 - 1.0;
  let ndc_y = 1.0 - (scaled_pt.y / max(globals.viewport.y, 1.0)) * 2.0;

  var out: VsOut;
  out.pos = vec4<f32>(ndc_x, ndc_y, 0.0, 1.0);
  out.local_px = raw_pt - center;
  out.size_px = g.rect.zw;
  out.flags_mat = g.flags_mat;
  out.pose = g.pose;
  out.squish = g.squish;
  out.world_px = scaled_pt;
  return out;
}

fn sd_round_box(p: vec2<f32>, b: vec2<f32>, r: f32) -> f32 {
  let q = abs(p) - b + vec2<f32>(r, r);
  return min(max(q.x, q.y), 0.0) + length(max(q, vec2<f32>(0.0, 0.0))) - r;
}

@fragment
fn fs_main(in: VsOut) -> @location(0) vec4<f32> {
  let flags = in.flags_mat & 0xFFFFu;
  if ((flags & 1u) == 0u) {
    discard;
  }
  let mat = (in.flags_mat >> 16u) & 0xFFFFu;
  let half_ext = in.size_px * 0.5;

  // 4-corner soft-body radius & edge indentation
  let qx = select(0u, 1u, in.local_px.x > 0.0);
  let qy = select(0u, 1u, in.local_px.y > 0.0);
  var corner_sq = in.squish.x;
  if (qx == 1u && qy == 0u) { corner_sq = in.squish.y; }
  if (qx == 1u && qy == 1u) { corner_sq = in.squish.z; }
  if (qx == 0u && qy == 1u) { corner_sq = in.squish.w; }

  let is_paper = globals.theme_id == 1u;
  let base_radius = select(12.0, 14.0, is_paper);
  let radius = clamp(base_radius + corner_sq * 0.65, 6.0, min(half_ext.x, half_ext.y));
  let shrunk_half = max(half_ext - vec2<f32>(corner_sq * 0.4, corner_sq * 0.3), vec2<f32>(4.0, 4.0));
  let d = sd_round_box(in.local_px, shrunk_half, radius);

  // Exterior mask prevents double-painting opaque fills behind crisp semantic DOM cards.
  let exterior = smoothstep(-0.6, 0.85, d);

  // Grounded downward-clamped StudioLight elevation shadow + tight contact shadow (warm-umber archival paper & obsidian penumbra).
  let elev = max(0.0, in.pose.x);
  let dx = clamp((in.world_px.x - globals.light_xy.x) / 560.0, -0.88, 0.88);
  let dy = clamp((in.world_px.y - globals.light_xy.y) / 640.0, -0.10, 1.0);
  let cast_off = vec2<f32>(
    dx * (1.0 + elev * 0.30),
    (1.9 + elev * 0.48) + dy * (0.9 + elev * 0.22)
  );
  let cast_d = sd_round_box(in.local_px - cast_off, shrunk_half, radius);
  let cast_blur = 10.0 + elev * 1.25;
  let cast_t = 1.0 - smoothstep(0.0, cast_blur, max(cast_d, 0.0));
  let base_alpha = select(0.18, 0.032, is_paper);
  let lift_alpha = select(0.24, 0.062, is_paper);
  let cast_a = (cast_t * cast_t) * (base_alpha + min(elev * 0.0075, lift_alpha)) * exterior;

  let contact_d = sd_round_box(in.local_px - vec2<f32>(0.0, 1.2), shrunk_half, radius);
  let contact_t = 1.0 - smoothstep(0.0, 3.6, max(contact_d, 0.0));
  let contact_a = (contact_t * contact_t) * select(0.22, 0.048, is_paper) * exterior;
  let shadow_a = clamp(cast_a + contact_a * (1.0 - cast_a), 0.0, 0.56);
  let shadow_rgb = select(vec3<f32>(0.016, 0.018, 0.028), vec3<f32>(0.086, 0.082, 0.075), is_paper);

  // Spring-smoothed StudioLight specular chamfer rim + subtle press compression halo along the 1.8px bevel edge.
  let dist_light = length(in.world_px - globals.light_xy);
  let spec_falloff = clamp(1.0 - dist_light / 540.0, 0.0, 1.0);
  let rim_band = 1.0 - smoothstep(0.0, 1.65, abs(d + 0.55));
  let top_bias = clamp((-in.local_px.y / max(half_ext.y, 1.0)) * 0.5 + 0.55, 0.12, 1.0);
  let press_energy = clamp((in.squish.x + in.squish.y + in.squish.z + in.squish.w) * 0.12, 0.0, 0.45);

  var rim_rgb = select(vec3<f32>(0.92, 0.94, 1.0), vec3<f32>(1.0, 0.995, 0.98), is_paper);
  var rim_strength = 0.08 + 0.24 * (spec_falloff * spec_falloff) * top_bias + press_energy * 0.22;
  if (mat == 4u) { // TactileAccent warm amber specular rim
    rim_rgb = vec3<f32>(1.0, 0.78, 0.34);
    rim_strength = 0.18 + 0.32 * spec_falloff * top_bias + press_energy * 0.28;
  } else if (mat == 3u) { // FrostedGlass crisp rim
    rim_strength = 0.14 + 0.28 * spec_falloff * top_bias;
  }
  let rim_a = clamp(rim_band * rim_strength, 0.0, 0.65);

  // Premultiplied rim over exterior shadow
  let out_a = rim_a + shadow_a * (1.0 - rim_a);
  let out_rgb = rim_rgb * rim_a + shadow_rgb * shadow_a * (1.0 - rim_a);
  return vec4<f32>(out_rgb, out_a);
}
`;

let sharedDevicePromise = null;
let sharedDevice = null;

export async function acquireSharedGpuDevice() {
  if (sharedDevice) return sharedDevice;
  if (typeof navigator === "undefined" || !navigator.gpu) return null;
  if (!sharedDevicePromise) {
    sharedDevicePromise = (async () => {
      try {
        const adapter = await navigator.gpu.requestAdapter({ powerPreference: "high-performance" });
        if (!adapter) return null;
        const dev = await adapter.requestDevice();
        sharedDevice = dev;
        dev.lost.then(() => {
          if (sharedDevice === dev) {
            sharedDevice = null;
            sharedDevicePromise = null;
          }
        });
        return dev;
      } catch {
        sharedDevicePromise = null;
        return null;
      }
    })();
  }
  return sharedDevicePromise;
}

export async function createSpatialGpuStage(hostCanvasContainer, onDeviceLostFallback) {
  const device = await acquireSharedGpuDevice();
  if (!device) return null;

  let canvas = hostCanvasContainer.querySelector("canvas[data-rabbit-gpu]");
  if (!canvas) {
    canvas = document.createElement("canvas");
    canvas.setAttribute("data-rabbit-gpu", "1");
    canvas.setAttribute("aria-hidden", "true");
    canvas.style.cssText = "position:absolute;inset:0;width:100%;height:100%;pointer-events:none;z-index:0;";
    hostCanvasContainer.prepend(canvas);
  }

  const ctx = canvas.getContext("webgpu");
  if (!ctx) return null;

  const format = navigator.gpu.getPreferredCanvasFormat();
  ctx.configure({ device, format, alphaMode: "premultiplied" });

  const shader = device.createShaderModule({ code: RABBIT_25D_WGSL });
  const pipeline = await device.createRenderPipelineAsync({
    layout: "auto",
    vertex: { module: shader, entryPoint: "vs_main" },
    fragment: {
      module: shader,
      entryPoint: "fs_main",
      targets: [
        {
          format,
          blend: {
            color: { operation: "add", srcFactor: "one", dstFactor: "one-minus-src-alpha" },
            alpha: { operation: "add", srcFactor: "one", dstFactor: "one-minus-src-alpha" },
          },
        },
      ],
    },
  });

  const uniformBuf = device.createBuffer({
    size: 32,
    usage: GPUBufferUsage.UNIFORM | GPUBufferUsage.COPY_DST,
  });
  let cap = 32;
  let groupBuf = device.createBuffer({
    size: cap * SPATIAL_GROUP_BYTES,
    usage: GPUBufferUsage.STORAGE | GPUBufferUsage.COPY_DST,
  });

  const makeBindGroup = () =>
    device.createBindGroup({
      layout: pipeline.getBindGroupLayout(0),
      entries: [
        { binding: 0, resource: { buffer: uniformBuf } },
        { binding: 1, resource: { buffer: groupBuf } },
      ],
    });
  let bindGroup = makeBindGroup();
  let destroyed = false;

  device.lost.then(() => {
    if (destroyed) return;
    destroyed = true;
    // Never destroy Wasm or DOM state — swap to fresh CSS fallback surface seamlessly.
    const fresh = canvas.cloneNode(false);
    canvas.replaceWith(fresh);
    onDeviceLostFallback?.(fresh);
  });

  const uniformData = new ArrayBuffer(32);
  const uf32 = new Float32Array(uniformData);
  const uu32 = new Uint32Array(uniformData);
  let lastBleedX = -1;
  let lastBleedY = -1;

  return {
    backend: "WebGPU",
    render(rawPlaneBytes, groupCount, vw, vh, dpr, lightX, lightY, themeId, _recedeBlur, rootRect = null) {
      if (destroyed || groupCount <= 0) return;
      // Outset backdrop canvas into available viewport gutter (up to STAGE_BLEED_PX) so card shadows never slice along container edges or exceed viewport bounds.
      let bleedX = STAGE_BLEED_PX;
      const bleedY = STAGE_BLEED_PX;
      if (rootRect && typeof window !== "undefined" && window.innerWidth > 0) {
        const leftGutter = Math.max(0, Math.floor(rootRect.left));
        const rightGutter = Math.max(0, Math.floor(window.innerWidth - rootRect.right));
        bleedX = Math.max(0, Math.min(STAGE_BLEED_PX, leftGutter, rightGutter));
      }
      if (bleedX !== lastBleedX || bleedY !== lastBleedY) {
        lastBleedX = bleedX;
        lastBleedY = bleedY;
        canvas.style.left = `${-bleedX}px`;
        canvas.style.top = `${-bleedY}px`;
        canvas.style.width = `calc(100% + ${bleedX * 2}px)`;
        canvas.style.height = `calc(100% + ${bleedY * 2}px)`;
      }
      const totalW = vw + bleedX * 2;
      const totalH = vh + bleedY * 2;
      const pw = Math.max(1, Math.round(totalW * dpr));
      const ph = Math.max(1, Math.round(totalH * dpr));
      if (canvas.width !== pw || canvas.height !== ph) {
        canvas.width = pw;
        canvas.height = ph;
      }
      if (groupCount > cap) {
        while (cap < groupCount) cap *= 2;
        groupBuf.destroy();
        groupBuf = device.createBuffer({
          size: cap * SPATIAL_GROUP_BYTES,
          usage: GPUBufferUsage.STORAGE | GPUBufferUsage.COPY_DST,
        });
        bindGroup = makeBindGroup();
      }

      uf32[0] = totalW;
      uf32[1] = totalH;
      uf32[2] = lightX + bleedX;
      uf32[3] = lightY + bleedY;
      uf32[4] = dpr;
      uu32[5] = themeId === THEME_ARCHIVAL_PAPER ? 1 : 0;
      uf32[6] = bleedX;
      uf32[7] = bleedY;

      device.queue.writeBuffer(uniformBuf, 0, uniformData);
      device.queue.writeBuffer(
        groupBuf,
        0,
        rawPlaneBytes.buffer,
        rawPlaneBytes.byteOffset,
        groupCount * SPATIAL_GROUP_BYTES
      );

      const encoder = device.createCommandEncoder();
      const pass = encoder.beginRenderPass({
        colorAttachments: [
          {
            view: ctx.getCurrentTexture().createView(),
            loadOp: "clear",
            clearValue: { r: 0, g: 0, b: 0, a: 0 },
            storeOp: "store",
          },
        ],
      });
      pass.setPipeline(pipeline);
      pass.setBindGroup(0, bindGroup);
      pass.draw(6, groupCount, 0, 0);
      pass.end();
      device.queue.submit([encoder.finish()]);
    },
    destroy() {
      if (destroyed) return;
      destroyed = true;
      try {
        ctx.unconfigure();
      } catch {}
      try {
        uniformBuf.destroy();
        groupBuf.destroy();
      } catch {}
      canvas.remove();
    },
  };
}

// ── adapters.mjs ──
// Universal Backend Transport Adapters (Rails 8+, Next.js Route Handlers, Rust/Go Capsule Apps).
// Enforces mutually exclusive auth modes, Idempotency-Key + workspaceEpoch guards,
// Pending -> Confirmed | Rejected | OutcomeUnknown reconciliation, and subscribe-before-snapshot SSE.

let reqSeq = 1;

export function makeIdempotencyKey(prefix = "rb") {
  const rand = Math.random().toString(36).slice(2, 10);
  return `${prefix}-${Date.now().toString(36)}-${(reqSeq++).toString(36)}-${rand}`;
}

export function parseServerTiming(headers) {
  const raw = typeof headers?.get === "function" ? headers.get("server-timing") : headers?.["server-timing"];
  if (!raw || typeof raw !== "string") return null;
  const durMatch = raw.match(/dur=([0-9.]+)/i);
  if (!durMatch) return null;
  const ms = Number(durMatch[1]);
  return Number.isFinite(ms) ? ms : null;
}

/**
 * Base transport enforcing mutually exclusive auth ("cookie" vs "bearer") and workspaceEpoch tagging.
 */
export function createRabbitTransport(options = {}) {
  const {
    authMode = "cookie", // "cookie" | "bearer" | "none" (NEVER mixes cookie + bearer!)
    getBearerToken = null,
    getCsrfToken = null,
    refreshCsrfToken = null,
    fetchImpl = globalThis.fetch,
    reconcileOnUnknown = null,
    timeoutMs = 15000,
    navigation = null,
  } = options;

  if (authMode !== "cookie" && authMode !== "bearer" && authMode !== "none") {
    throw new Error(`Invalid RabbitTransport authMode: ${authMode}`);
  }

  let workspaceEpoch = 1;
  const activeControllers = new Set();

  function buildHeaders(method, extraHeaders = {}, idempotencyKey = null) {
    const h = { Accept: "application/json", ...extraHeaders };
    const isMutation = method !== "GET" && method !== "HEAD";
    if (isMutation) {
      if (!h["Content-Type"]) h["Content-Type"] = "application/json";
      if (idempotencyKey) h["Idempotency-Key"] = idempotencyKey;
    }
    if (authMode === "cookie") {
      if (isMutation && typeof getCsrfToken === "function") {
        const token = getCsrfToken();
        if (token) h["X-CSRF-Token"] = token;
      }
      delete h.Authorization;
      delete h.authorization;
    } else if (authMode === "bearer") {
      const tok = typeof getBearerToken === "function" ? getBearerToken() : null;
      if (tok) h.Authorization = `Bearer ${tok}`;
      delete h["X-CSRF-Token"];
    }
    return h;
  }

  async function request(method, url, { body = undefined, optimistic = false, headers = {}, idempotencyKey = undefined } = {}) {
    const capturedEpoch = workspaceEpoch;
    const isMutation = method !== "GET" && method !== "HEAD";
    if (isMutation) navigation?.invalidate();
    const idemKey = isMutation ? (idempotencyKey ?? makeIdempotencyKey()) : null;
    const controller = new AbortController();
    activeControllers.add(controller);
    const timer = setTimeout(() => controller.abort(new Error("timeout")), timeoutMs);

    try {
      const doFetch = async () =>
        fetchImpl(url, {
          method,
          headers: buildHeaders(method, headers, idemKey),
          credentials: authMode === "cookie" ? "same-origin" : "omit",
          body: body !== undefined ? (typeof body === "string" ? body : JSON.stringify(body)) : undefined,
          signal: controller.signal,
        });

      let res = await doFetch();

      // Rails CSRF token rotation after reset_session: refresh once on typed 422 CSRF expiry if idempotent
      if (res.status === 422 && authMode === "cookie" && typeof refreshCsrfToken === "function" && idemKey) {
        const refreshed = await refreshCsrfToken();
        if (refreshed && capturedEpoch === workspaceEpoch) {
          res = await doFetch();
        }
      }

      if (capturedEpoch !== workspaceEpoch) {
        return { phase: "StaleDiscarded", status: 0, data: null, serverMs: null, idempotencyKey: idemKey };
      }

      const serverMs = parseServerTiming(res.headers);
      const text = await res.text();
      let data = null;
      if (text) {
        try {
          data = JSON.parse(text);
        } catch {
          data = text;
        }
      }

      if (res.ok) {
        return { phase: "Confirmed", status: res.status, data, serverMs, idempotencyKey: idemKey };
      }
      if (res.status >= 500 && isMutation) {
        if (typeof reconcileOnUnknown === "function") {
          await reconcileOnUnknown({ url, idempotencyKey: idemKey, workspaceEpoch: capturedEpoch });
        }
        return { phase: "OutcomeUnknown", status: res.status, data, serverMs, idempotencyKey: idemKey };
      }
      return { phase: "Rejected", status: res.status, data, serverMs, idempotencyKey: idemKey, optimistic };
    } catch (err) {
      if (capturedEpoch !== workspaceEpoch) {
        return { phase: "StaleDiscarded", status: 0, data: null, serverMs: null, idempotencyKey: idemKey };
      }
      if (isMutation && typeof reconcileOnUnknown === "function") {
        await reconcileOnUnknown({ url, idempotencyKey: idemKey, workspaceEpoch: capturedEpoch, error: err });
      }
      return {
        phase: isMutation ? "OutcomeUnknown" : "Rejected",
        status: 0,
        data: null,
        error: err instanceof Error ? err.message : String(err),
        serverMs: null,
        idempotencyKey: idemKey,
      };
    } finally {
      if (isMutation) navigation?.invalidate();
      clearTimeout(timer);
      activeControllers.delete(controller);
    }
  }

  return {
    get workspaceEpoch() {
      return workspaceEpoch;
    },
    bumpWorkspaceEpoch() {
      navigation?.invalidate();
      workspaceEpoch += 1;
      for (const c of activeControllers) c.abort(new Error("workspace_switched"));
      activeControllers.clear();
      return workspaceEpoch;
    },
    get: (url, opts) => request("GET", url, opts),
    post: (url, body, opts = {}) => request("POST", url, { ...opts, body }),
    patch: (url, body, opts = {}) => request("PATCH", url, { ...opts, body }),
    delete: (url, opts = {}) => request("DELETE", url, { ...opts, optimistic: false }),
    destroy() {
      navigation?.invalidate();
      for (const c of activeControllers) c.abort(new Error("destroyed"));
      activeControllers.clear();
    },
  };
}

export function createRailsAdapter(opts = {}) {
  const readMetaCsrf = () =>
    typeof document !== "undefined"
      ? document.querySelector('meta[name="csrf-token"]')?.getAttribute("content") ?? null
      : null;
  return createRabbitTransport({
    authMode: "cookie",
    getCsrfToken: opts.getCsrfToken ?? readMetaCsrf,
    refreshCsrfToken: opts.refreshCsrfToken ?? null,
    ...opts,
  });
}

export function createNextAdapter(opts = {}) {
  return createRabbitTransport({
    authMode: opts.authMode ?? "cookie",
    ...opts,
  });
}

/**
 * Rust & Go Capsule Adapter (Single-Binary Axum & Go Servers):
 * - Same-origin cookie session (never mixes Bearer headers on /app)
 * - Subscribe-before-snapshot named SSE invalidation (`ready`, `ledger`, `resync`)
 * - Monotonic ledgerVersion check + workspaceEpoch cancellation
 */
export function createCapsuleAdapter(opts = {}) {
  const transport = createRabbitTransport({
    authMode: "cookie",
    ...opts,
  });

  let sse = null;
  let maxSeenVersion = 0;

  function connectInvalidationStream(sseUrl, { onInvalidate, EventSourceImpl = globalThis.EventSource } = {}) {
    if (sse) {
      sse.close();
      sse = null;
    }
    if (typeof EventSourceImpl !== "function") return () => {};
    const epochAtOpen = transport.workspaceEpoch;
    const source = new EventSourceImpl(sseUrl, { withCredentials: true });
    sse = source;

    const handleEvent = (ev) => {
      if (epochAtOpen !== transport.workspaceEpoch) {
        source.close();
        return;
      }
      let parsed = null;
      if (ev?.data) {
        try {
          parsed = JSON.parse(ev.data);
        } catch {
          parsed = ev.data;
        }
      }
      const ver = Number(parsed?.version ?? parsed?.ledger_version ?? 0);
      if (ver > 0) {
        if (ver <= maxSeenVersion) return;
        maxSeenVersion = ver;
      }
      opts.navigation?.invalidate();
      onInvalidate?.({ type: ev?.type ?? "message", version: ver || null, payload: parsed });
    };

    source.addEventListener("ready", handleEvent);
    source.addEventListener("ledger", handleEvent);
    source.addEventListener("resync", handleEvent);
    source.onmessage = handleEvent;

    return () => {
      source.close();
      if (sse === source) sse = null;
    };
  }

  return {
    ...transport,
    connectInvalidationStream,
    switchWorkspace() {
      if (sse) {
        sse.close();
        sse = null;
      }
      maxSeenVersion = 0;
      return transport.bumpWorkspaceEpoch();
    },
    destroy() {
      if (sse) {
        sse.close();
        sse = null;
      }
      transport.destroy();
    },
  };
}

// ── navigation.mjs ──
// RabbitUI · MIT. Use native prefetch for documents and one-shot reads for
// views already in the DOM. Neither path intercepts clicks or replaces history.
export function installRabbitNavigation(root = document, { fetchImpl = globalThis.fetch } = {}) {
  const doc = root.ownerDocument || root;
  const win = doc.defaultView;
  const previews = new Map();
  const hints = new Map();
  const selector = "a[data-preload][href], [data-preload-src]";
  let pending, pressed, generation = 0;

  function local(value) {
    if (!value || !value.trim() || value.trim().startsWith("#")) return;
    try {
      const url = new URL(value, doc.baseURI);
      if (!/^https?:$/.test(url.protocol) || url.origin !== win.location.origin ||
          url.username || url.password) return;
      url.hash = "";
      return url.href;
    } catch { return; }
  }

  function hint(url) {
    if (url === win.location.href.split("#")[0] || hints.has(url) || hints.size >= 8) return;
    const link = doc.createElement("link");
    link.rel = "prefetch";
    link.as = "document";
    link.href = url;
    link.fetchPriority = "low";
    function remove() {
      clearTimeout(timer);
      if (hints.get(url) === remove) hints.delete(url);
      link.remove();
    }
    const timer = setTimeout(remove, 5000);
    hints.set(url, remove);
    link.onerror = remove;
    doc.head.append(link);
  }

  function get(url, signal) {
    return fetchImpl(url, {
      method: "GET", cache: "no-store", credentials: "same-origin", mode: "same-origin", redirect: "error",
      headers: { Accept: "application/json" }, signal, priority: signal ? "low" : "auto",
    });
  }

  function warm(url) {
    if (previews.has(url) || previews.size >= 4) return;
    const controller = new AbortController();
    function discard() {
      clearTimeout(timer);
      if (previews.get(url) === entry) previews.delete(url);
      controller.abort();
    }
    let timer = setTimeout(discard, 1200);
    const entry = { discard };
    previews.set(url, entry);
    entry.ready = (async () => {
      try {
        const response = await get(url, controller.signal);
        if (!response.ok || response.redirected || !response.headers.get("content-type")?.includes("json")) {
          discard();
          return;
        }
        const data = await response.json();
        if (controller.signal.aborted) return;
        clearTimeout(timer);
        // A no-store response may satisfy an already waiting read, never a later click.
        if (/\bno-store\b/i.test(response.headers.get("cache-control") || "")) {
          previews.delete(url);
        } else {
          entry.expires = Date.now() + 5000;
          timer = setTimeout(discard, 5000);
        }
        return { data };
      } catch { discard(); }
    })();
  }

  async function read(value) {
    const url = local(value);
    if (!url) throw new TypeError("Expected a same-origin JSON URL");
    // Keyboard activation may beat the hover timer. Avoid a second, late GET.
    cancel();
    const epoch = generation;
    const entry = previews.get(url);
    if (entry && !entry.claimed && (entry.expires === undefined || Date.now() < entry.expires)) {
      entry.claimed = true;
      const result = await entry.ready;
      entry.discard();
      if (epoch !== generation) throw new DOMException("Navigation invalidated", "AbortError");
      if (result) return result.data;
    }
    const response = await get(url);
    if (!response.ok) throw new Error("GET failed: " + response.status);
    const data = await response.json();
    if (epoch !== generation) throw new DOMException("Navigation invalidated", "AbortError");
    return data;
  }

  function cancel() {
    clearTimeout(pending?.timer);
    pending = undefined;
  }
  function invalidate() {
    generation++;
    pressed = undefined;
    cancel();
    for (const entry of previews.values()) entry.discard();
    for (const remove of hints.values()) remove();
  }
  function intent(event) {
    const el = event.target.closest?.(selector);
    if (!el || !root.contains(el)) return;
    if (event.type === "focusin" && pressed === el) return;
    if (event.type !== "pointerdown" && event.relatedTarget?.nodeType && el.contains(event.relatedTarget)) return;
    if (event.type === "pointerout" || event.type === "focusout" || event.type === "pointercancel") {
      if (pending?.el === el) cancel();
      if (pressed === el) pressed = undefined;
      return;
    }
    cancel();
    if (event.defaultPrevented || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    const start = () => {
      pending = undefined;
      const nav = win.navigator;
      if (!root.contains(el) || doc.hidden || nav.onLine === false || nav.connection?.saveData ||
          el.closest('[disabled], [aria-disabled="true"], [aria-current="page"], [data-preload="off"], [inert]') ||
          el.matches('[download], [target]:not([target="_self" i]), [data-method], [data-turbo-method], [rel~="external"]')) return;
      const src = el.getAttribute("data-preload-src");
      const url = local(src ?? el.getAttribute("href"));
      if (url) src !== null ? warm(url) : hint(url);
    };
    if (event.type === "pointerdown") {
      if (event.button === 0 && event.isPrimary !== false) {
        pressed = el;
        start();
      }
    } else if (event.pointerType !== "touch") {
      pending = { el, timer: setTimeout(start, 65) };
    }
  }
  const events = ["pointerover", "focusin", "pointerdown", "pointerout", "focusout", "pointercancel"];
  const hide = () => { if (doc.hidden) invalidate(); };
  for (const type of events) root.addEventListener(type, intent);
  doc.addEventListener("visibilitychange", hide);
  doc.addEventListener("submit", invalidate, true);
  win.addEventListener("pagehide", invalidate);
  return {
    read, invalidate,
    destroy() {
      invalidate();
      for (const type of events) root.removeEventListener(type, intent);
      doc.removeEventListener("visibilitychange", hide);
      doc.removeEventListener("submit", invalidate, true);
      win.removeEventListener("pagehide", invalidate);
    },
  };
}

// ── surface.mjs ──
// Instance-scoped Dual-Plane 2.5D Surface (Blood Wasm + Single-Device WebGPU + matrix3d Semantic DOM).



const wasmBytesCache = new Map();

export async function loadRabbitWasmInstance(wasmSource) {
  let bytes;
  if (wasmSource instanceof ArrayBuffer || ArrayBuffer.isView(wasmSource)) {
    bytes = wasmSource instanceof ArrayBuffer ? wasmSource : wasmSource.buffer.slice(wasmSource.byteOffset, wasmSource.byteOffset + wasmSource.byteLength);
  } else {
    let p = wasmBytesCache.get(wasmSource);
    if (!p) {
      p = fetch(wasmSource).then((r) => {
        if (!r.ok) throw new Error(`RabbitUI wasm fetch failed: ${r.status}`);
        return r.arrayBuffer();
      });
      wasmBytesCache.set(wasmSource, p);
    }
    bytes = await p;
  }
  const { module, instance } = await WebAssembly.instantiate(bytes, {});
  if (WebAssembly.Module.imports(module).length > 0) {
    throw new Error("RabbitUI Wasm kernel must have zero imports");
  }
  if (typeof instance.exports.__wasm_call_ctors === "function") {
    instance.exports.__wasm_call_ctors();
  }
  const abi = instance.exports.rabbit_abi_version() >>> 0;
  if (abi !== SPATIAL_ABI_VERSION) {
    throw new Error(`RabbitUI Spatial ABI mismatch: expected ${SPATIAL_ABI_VERSION}, got ${abi}`);
  }
  return instance.exports;
}

/**
 * Wraps a loaded Blood Wasm export object into a safe linear-memory kernel session.
 * All plane allocations happen BEFORE reading `e.memory.buffer` so `memory.grow` never detaches views.
 */
export function createKernelSession(e, { theme = THEME_OBSIDIAN, width = 1280, height = 800, reducedMotion = false, capacity = 32 } = {}) {
  const handle = e.rabbit_create(theme, width, height, reducedMotion ? 1 : 0, capacity);
  if (!handle) throw new Error("rabbit_create returned null handle");

  let planePtr = 0;
  let planeCapWords = 0;
  let dead = false;

  function ensurePlaneWords(wordsNeeded) {
    if (wordsNeeded <= planeCapWords) return;
    let nextWords = planeCapWords > 0 ? planeCapWords : 64;
    while (nextWords < wordsNeeded) nextWords *= 2;
    if (planePtr) {
      e.blood_free(planePtr, planeCapWords * 4);
      planePtr = 0;
      planeCapWords = 0;
    }
    planePtr = e.blood_alloc(nextWords * 4, 16) >>> 0;
    if (!planePtr) throw new Error(`blood_alloc failed for ${nextWords * 4} bytes`);
    planeCapWords = nextWords;
  }

  function snapshotGroups() {
    if (dead) return { groups: [], rawBytes: new Uint8Array(0), count: 0 };
    const count = e.rabbit_group_count(handle) >>> 0;
    if (count === 0) return { groups: [], rawBytes: new Uint8Array(0), count: 0 };
    const words = count * SPATIAL_GROUP_WORDS;
    ensurePlaneWords(words);
    const copiedWords = e.rabbit_copy_groups(handle, planePtr, planeCapWords) >>> 0;
    const validGroups = Math.min(count, Math.floor(copiedWords / SPATIAL_GROUP_WORDS));
    // Re-acquire memory.buffer strictly AFTER all allocations and Wasm calls complete
    const buf = e.memory.buffer;
    const rawBytes = new Uint8Array(buf, planePtr, validGroups * SPATIAL_GROUP_BYTES);
    const groups = decodeSpatialPlane(buf, planePtr, validGroups);
    return { groups, rawBytes, count: validGroups };
  }

  return {
    get destroyed() {
      return dead;
    },
    addGroup(spec) {
      if (dead) return -1;
      return (
        e.rabbit_add_group(
          handle,
          spec.groupId >>> 0,
          (spec.parentId ?? 0) >>> 0,
          (spec.flags ?? (FLAG_VISIBLE | FLAG_INTERACTIVE)) >>> 0,
          (spec.material ?? MAT_OBSIDIAN_CARD) >>> 0,
          (spec.band ?? 1) >>> 0,
          (spec.role ?? ROLE_CARD) >>> 0,
          spec.x ?? 0,
          spec.y ?? 0,
          spec.w ?? 100,
          spec.h ?? 44,
          spec.baseZ ?? 0,
          spec.maxTiltDeg ?? 2.2,
          spec.squishAmp ?? 2.0
        ) >>> 0
      );
    },
    updateRect(groupId, x, y, w, h) {
      if (!dead) e.rabbit_update_rect(handle, groupId >>> 0, x, y, w, h);
    },
    animateRect(groupId, x, y, w, h) {
      if (dead) return;
      if (typeof e.rabbit_animate_rect === "function") {
        e.rabbit_animate_rect(handle, groupId >>> 0, x, y, w, h);
      } else {
        e.rabbit_update_rect(handle, groupId >>> 0, x, y, w, h);
      }
    },
    setVisible(groupId, visible) {
      if (!dead && typeof e.rabbit_set_visible === "function") {
        e.rabbit_set_visible(handle, groupId >>> 0, visible ? 1 : 0);
      }
    },
    setBaseZ(groupId, z) {
      if (!dead) e.rabbit_set_base_z(handle, groupId >>> 0, z);
    },
    setModal(modalGroupId) {
      if (!dead) e.rabbit_set_modal(handle, modalGroupId >>> 0);
    },
    setFocused(groupId) {
      if (!dead) e.rabbit_set_focused(handle, groupId >>> 0);
    },
    setDragging(groupId) {
      if (!dead) e.rabbit_set_dragging(handle, groupId >>> 0);
    },
    setViewport(vw, vh) {
      if (!dead) e.rabbit_set_viewport(handle, vw, vh);
    },
    setTheme(themeId) {
      if (!dead) e.rabbit_set_theme(handle, themeId >>> 0);
    },
    pointerMove(px, py) {
      return dead ? 0 : e.rabbit_pointer_move(handle, px, py) >>> 0;
    },
    pointerDown(px, py) {
      return dead ? 0 : e.rabbit_pointer_down(handle, px, py) >>> 0;
    },
    pointerUp(px, py) {
      return dead ? 0 : e.rabbit_pointer_up(handle, px, py) >>> 0;
    },
    pointerCancel() {
      if (!dead) e.rabbit_pointer_cancel(handle);
    },
    registerAction(actionId, groupId, confirmGuard = false) {
      if (!dead) e.rabbit_register_action(handle, actionId >>> 0, groupId >>> 0, confirmGuard ? 1 : 0);
    },
    triggerAction(actionId, argsHash = 1n, fromAgent = false) {
      if (dead) return 0;
      const code = e.rabbit_trigger_action(handle, actionId >>> 0, BigInt(argsHash), fromAgent ? 1 : 0) >>> 0;
      return code; // 1 = Dispatched, 2 = AwaitingHumanConfirm, 0 = RejectedInvalid
    },
    confirmAction(actionId, argsHash = 1n) {
      if (dead) return false;
      return (e.rabbit_confirm_action(handle, actionId >>> 0, BigInt(argsHash)) >>> 0) === 1;
    },
    cancelAction() {
      if (!dead) e.rabbit_cancel_action(handle);
    },
    switchWorkspace() {
      return dead ? 0n : e.rabbit_switch_workspace(handle);
    },
    step(dtMs) {
      if (dead) return { wakeup: 0, groups: [], rawBytes: new Uint8Array(0), count: 0, lightX: 0, lightY: 0, recedeBlur: 0 };
      const wakeup = e.rabbit_step(handle, dtMs) >>> 0;
      const lightX = e.rabbit_light_x(handle);
      const lightY = e.rabbit_light_y(handle);
      const recedeBlur = e.rabbit_recede_blur(handle);
      const snap = snapshotGroups();
      return { wakeup, lightX, lightY, recedeBlur, ...snap };
    },
    snapshotGroups,
    destroy() {
      if (dead) return;
      dead = true;
      if (planePtr) {
        e.blood_free(planePtr, planeCapWords * 4);
        planePtr = 0;
        planeCapWords = 0;
      }
      e.rabbit_destroy(handle);
    },
  };
}

/**
 * Hardware-accelerated WAAPI FLIP glide for intentional on-screen layout moves (e.g. Kanban card lane transfer).
 * Never floats from (0,0): measures exact pre-mutation rect, mutates DOM synchronously, and arcs smoothly into place.
 */
export function flipElement(el, mutateDomFn, { duration = 195, liftPx = 4 } = {}) {
  if (!el || typeof mutateDomFn !== "function") return;
  const reduced =
    typeof window !== "undefined" && (window.matchMedia?.("(prefers-reduced-motion: reduce)")?.matches ?? false);
  const first = typeof el.getBoundingClientRect === "function" ? el.getBoundingClientRect() : null;
  mutateDomFn();
  if (reduced || !first || first.width < 2 || first.height < 2 || typeof el.animate !== "function") return;
  const last = el.getBoundingClientRect();
  if (last.width < 2 || last.height < 2) return;
  const dx = first.left - last.left;
  const dy = first.top - last.top;
  if (Math.hypot(dx, dy) < 1.5) return;
  el.animate(
    [
      { transform: `translate3d(${dx.toFixed(1)}px, ${dy.toFixed(1)}px, 0) scale(1)` },
      {
        transform: `translate3d(${(dx * 0.36).toFixed(1)}px, ${(dy * 0.36 - liftPx).toFixed(1)}px, 0) scale(1.016)`,
        offset: 0.44,
      },
      { transform: "translate3d(0, 0, 0) scale(1)" },
    ],
    {
      duration,
      easing: "cubic-bezier(0.23, 1, 0.32, 1)",
    }
  );
}

function isGroupElementVisible(el, rect) {
  if (!el || !rect || rect.width < 2 || rect.height < 2) return false;
  if (typeof el.closest === "function") {
    if (el.closest("[hidden]")) return false;
    const closedDetails = el.closest("details:not([open])");
    if (closedDetails) {
      const summary = closedDetails.querySelector("summary");
      if (!summary || !summary.contains(el)) return false;
    }
  }
  return true;
}

/**
 * Mounts an instance-scoped Dual-Plane 2.5D RabbitUI surface on `root`.
 * Zero singleton DOM IDs: safe to mount/destroy 50+ times or run side-by-side islands.
 */
export async function mountRabbitSurface(root, options = {}) {
  const {
    wasmUrl = "/assets/rabbit-runtime.wasm",
    theme = "obsidian",
    enableGpu = true,
    onCommandPalette = null,
    onConfirmRequired = null,
    onStateChange = null,
  } = options;

  let cancelled = false;
  let themeId = theme === "paper" || theme === THEME_ARCHIVAL_PAPER ? THEME_ARCHIVAL_PAPER : THEME_OBSIDIAN;
  const reducedMotion =
    typeof window !== "undefined" && (window.matchMedia?.("(prefers-reduced-motion: reduce)")?.matches ?? false);

  const exports = await loadRabbitWasmInstance(wasmUrl);
  if (cancelled) return null;

  const rect = root.getBoundingClientRect();
  const kernel = createKernelSession(exports, {
    theme: themeId,
    width: Math.max(rect.width, 320),
    height: Math.max(rect.height, 240),
    reducedMotion,
    capacity: 48,
  });

  root.style.position = root.style.position || "relative";
  const domMap = new Map();
  const actionMap = new Map();
  let nextAutoId = 100;

  function scanSemanticGroups() {
    const rootRect = root.getBoundingClientRect();
    kernel.setViewport(Math.max(rootRect.width, 1), Math.max(rootRect.height, 1));
    const els = root.querySelectorAll("[data-rabbit-group]");
    for (const el of els) {
      let gid = Number(el.getAttribute("data-rabbit-id") || 0);
      const r = el.getBoundingClientRect();
      const visible = isGroupElementVisible(el, r);
      const x = r.left - rootRect.left;
      const y = r.top - rootRect.top;
      const w = Math.max(r.width, 1);
      const h = Math.max(r.height, 1);
      if (!gid) {
        // Never register hidden [hidden] tab panels at (0,0); wait until revealed so frame 0 snaps cleanly.
        if (!visible) continue;
        gid = nextAutoId++;
        el.setAttribute("data-rabbit-id", String(gid));
        el.setAttribute("data-rabbit-ready", "1");
        const kind = el.getAttribute("data-rabbit-group") || "card";
        const role =
          kind === "button"
            ? ROLE_BUTTON
            : kind === "tab"
            ? ROLE_TAB
            : kind === "dialog"
            ? ROLE_DIALOG
            : kind === "input"
            ? ROLE_INPUT
            : kind === "table"
            ? ROLE_TABLE
            : ROLE_CARD;
        const material =
          kind === "accent" || el.dataset.rabbitAccent === "1"
            ? MAT_TACTILE_ACCENT
            : kind === "dialog"
            ? MAT_FROSTED_GLASS
            : MAT_OBSIDIAN_CARD;
        const baseZ = Number(el.dataset.rabbitZ || 0);
        kernel.addGroup({
          groupId: gid,
          role,
          material,
          x,
          y,
          w,
          h,
          baseZ,
          maxTiltDeg: role === ROLE_INPUT || role === ROLE_TABLE ? 0 : Number(el.dataset.rabbitTilt ?? 1.8),
          squishAmp: role === ROLE_INPUT || role === ROLE_TABLE ? 0 : Number(el.dataset.rabbitSquish ?? 2.0),
        });
        const actionName = el.getAttribute("data-agent-action");
        if (actionName) {
          const confirmGuard = el.hasAttribute("data-agent-confirm");
          kernel.registerAction(gid, gid, confirmGuard);
          actionMap.set(actionName, { actionId: gid, confirmGuard, el });
        }
        domMap.set(gid, { el, baseZ, role, visible: true, lastTransform: "none" });
      } else {
        const meta = domMap.get(gid);
        if (!visible) {
          if (meta && meta.visible) {
            meta.visible = false;
            kernel.setVisible(gid, false);
            if (meta.lastTransform !== "none") {
              el.style.transform = "none";
              el.style.willChange = "auto";
              meta.lastTransform = "none";
            }
          }
          continue;
        }
        if (meta && !meta.visible) {
          meta.visible = true;
          kernel.setVisible(gid, true);
        }
        kernel.updateRect(gid, x, y, w, h);
      }
    }
  }

  scanSemanticGroups();

  let gpuStage = null;
  if (enableGpu && typeof document !== "undefined") {
    gpuStage = await createSpatialGpuStage(root, () => {
      gpuStage = null;
      if (root?.dataset) delete root.dataset.rabbitBackend;
    });
    if (gpuStage && root?.dataset) {
      root.dataset.rabbitBackend = "webgpu";
    }
  }

  let rafId = 0;
  let lastTs = 0;
  let pendingPointer = null;
  let paused = false;
  let activePressedEl = null;
  let lastLightX = -9999;
  let lastLightY = -9999;

  function setPressedDomElement(nextEl) {
    if (activePressedEl === nextEl) return;
    if (activePressedEl) activePressedEl.removeAttribute("data-rabbit-pressed");
    activePressedEl = nextEl || null;
    if (activePressedEl) activePressedEl.setAttribute("data-rabbit-pressed", "1");
  }

  let lastReportedState = "";

  function applyFrame(frame) {
    const rootRect = root.getBoundingClientRect();
    const dpr = Math.min((typeof window !== "undefined" ? window.devicePixelRatio : 1) || 1, 2);
    if (Math.abs(frame.lightX - lastLightX) > 0.25 || Math.abs(frame.lightY - lastLightY) > 0.25) {
      lastLightX = frame.lightX;
      lastLightY = frame.lightY;
      root.style.setProperty("--rabbit-lx", `${frame.lightX.toFixed(1)}px`);
      root.style.setProperty("--rabbit-ly", `${frame.lightY.toFixed(1)}px`);
    }
    if (gpuStage) {
      gpuStage.render(
        frame.rawBytes,
        frame.count,
        Math.max(rootRect.width, 1),
        Math.max(rootRect.height, 1),
        dpr,
        frame.lightX,
        frame.lightY,
        themeId,
        frame.recedeBlur,
        rootRect
      );
    }
    for (const g of frame.groups) {
      const meta = domMap.get(g.groupId);
      if (!meta || !meta.visible) continue;
      const isReceded = (g.flags & FLAG_RECEDED) !== 0;
      // Keep resting DOM elements at exact transform: "none" (1:1 subpixel typography, zero boot pop).
      const deltaZ = isReceded ? g.z : g.z - meta.baseZ;
      const nextTransform = computeMatrix3d(deltaZ, g.tiltX, g.tiltY, g.scale);
      if (nextTransform !== meta.lastTransform) {
        meta.el.style.willChange = nextTransform === "none" ? "auto" : "transform";
        meta.el.style.transform = nextTransform;
        meta.lastTransform = nextTransform;
      }
    }
    const stateKey = `${frame.wakeup === WAKEUP_NOW ? 1 : 0}:${gpuStage ? "WebGPU" : "CSS-2.5D"}:${frame.count}`;
    if (stateKey !== lastReportedState) {
      lastReportedState = stateKey;
      onStateChange?.({
        awake: frame.wakeup === WAKEUP_NOW,
        backend: gpuStage ? "WebGPU" : "CSS-2.5D",
        groupCount: frame.count,
        recedeBlur: frame.recedeBlur,
        lightX: frame.lightX,
        lightY: frame.lightY,
      });
    }
  }

  function tick(ts) {
    if (cancelled || paused || kernel.destroyed) {
      rafId = 0;
      return;
    }
    if (pendingPointer) {
      kernel.pointerMove(pendingPointer.x, pendingPointer.y);
      pendingPointer = null;
    }
    const dt = lastTs ? Math.min(32, ts - lastTs) : 8.333;
    lastTs = ts;
    const frame = kernel.step(dt);
    applyFrame(frame);
    if (frame.wakeup === WAKEUP_NOW) {
      rafId = requestAnimationFrame(tick);
    } else {
      rafId = 0;
      lastTs = 0;
    }
  }

  function wake() {
    if (cancelled || paused || kernel.destroyed) return;
    if (!rafId && typeof requestAnimationFrame === "function") {
      rafId = requestAnimationFrame(tick);
    }
  }

  const toLocal = (ev) => {
    const r = root.getBoundingClientRect();
    return { x: ev.clientX - r.left, y: ev.clientY - r.top };
  };

  const onPointerMove = (ev) => {
    pendingPointer = toLocal(ev);
    wake();
  };
  const onPointerDown = (ev) => {
    const pt = toLocal(ev);
    const hitId = kernel.pointerDown(pt.x, pt.y);
    setPressedDomElement(hitId ? domMap.get(hitId)?.el ?? null : null);
    wake();
  };
  const onPointerUp = (ev) => {
    const pt = toLocal(ev);
    kernel.pointerUp(pt.x, pt.y);
    setPressedDomElement(null);
    wake();
  };
  const onPointerCancel = () => {
    kernel.pointerCancel();
    setPressedDomElement(null);
    wake();
  };
  const onFocusIn = (ev) => {
    const grp = ev.target?.closest?.("[data-rabbit-id]");
    kernel.setFocused(grp ? Number(grp.getAttribute("data-rabbit-id")) : 0);
    wake();
  };
  const onFocusOut = () => {
    kernel.setFocused(0);
    wake();
  };
  const onKeyDown = (ev) => {
    if ((ev.metaKey || ev.ctrlKey) && ev.key.toLowerCase() === "k") {
      if (onCommandPalette) {
        ev.preventDefault();
        onCommandPalette();
      }
    } else if (ev.key === "Escape") {
      kernel.cancelAction();
      kernel.setModal(0);
      wake();
    }
  };

  const onWindowResize = () => {
    if (cancelled || kernel.destroyed) return;
    scanSemanticGroups();
    applyFrame(kernel.step(0));
  };

  root.addEventListener("pointermove", onPointerMove, { passive: true });
  root.addEventListener("pointerdown", onPointerDown, { passive: true });
  if (typeof window !== "undefined") {
    window.addEventListener("pointerup", onPointerUp, { passive: true });
    window.addEventListener("resize", onWindowResize, { passive: true });
  }
  root.addEventListener("pointercancel", onPointerCancel, { passive: true });
  root.addEventListener("focusin", onFocusIn);
  root.addEventListener("focusout", onFocusOut);
  window.addEventListener("keydown", onKeyDown);

  const ro =
    typeof ResizeObserver === "function"
      ? new ResizeObserver(() => {
          if (cancelled || kernel.destroyed) return;
          scanSemanticGroups();
          applyFrame(kernel.step(0));
        })
      : null;
  ro?.observe(root);

  let moRafId = 0;
  function recordAffectsSpatialGroups(records) {
    for (const rec of records) {
      if (rec.type === "attributes") return true;
      if (rec.type === "childList") {
        for (const n of rec.addedNodes) {
          if (n.nodeType === 1 && (n.hasAttribute?.("data-rabbit-group") || n.querySelector?.("[data-rabbit-group]"))) {
            return true;
          }
        }
        for (const n of rec.removedNodes) {
          if (n.nodeType === 1 && (n.hasAttribute?.("data-rabbit-group") || n.querySelector?.("[data-rabbit-group]"))) {
            return true;
          }
        }
      }
    }
    return false;
  }
  const mo =
    typeof MutationObserver === "function"
      ? new MutationObserver((records) => {
          if (moRafId || cancelled || kernel.destroyed) return;
          if (!recordAffectsSpatialGroups(records)) return;
          const scheduleFn = typeof requestAnimationFrame === "function" ? requestAnimationFrame : (fn) => setTimeout(fn, 16);
          moRafId = scheduleFn(() => {
            moRafId = 0;
            if (cancelled || kernel.destroyed) return;
            scanSemanticGroups();
            applyFrame(kernel.step(0));
          });
        })
      : null;
  mo?.observe(root, { attributes: true, attributeFilter: ["hidden", "open"], subtree: true, childList: true });

  const io =
    typeof IntersectionObserver === "function"
      ? new IntersectionObserver((entries) => {
          const vis = entries.some((e) => e.isIntersecting);
          paused = !vis;
          if (vis) wake();
        })
      : null;
  io?.observe(root);

  // Agent & WebMCP contract
  const agent = {
    snapshot() {
      const snap = kernel.snapshotGroups();
      return {
        abi: SPATIAL_ABI_VERSION,
        backend: gpuStage ? "WebGPU" : "CSS-2.5D",
        groups: snap.groups.length,
        actions: [...actionMap.entries()].map(([name, meta]) => ({
          name,
          actionId: meta.actionId,
          confirmGuard: meta.confirmGuard,
        })),
      };
    },
    act(actionName, argsHash = 1n) {
      const meta = actionMap.get(actionName);
      if (!meta) return { status: "rejected" };
      const code = kernel.triggerAction(meta.actionId, argsHash, true);
      wake();
      if (code === 2) {
        onConfirmRequired?.({ actionName, actionId: meta.actionId, argsHash });
        return { status: "awaiting_human_confirm", actionId: meta.actionId };
      }
      return { status: code === 1 ? "dispatched" : "rejected", actionId: meta.actionId };
    },
  };

  const navigation = options.navigation === false ? null : installRabbitNavigation(root);
  // Step initial resting frame synchronously
  applyFrame(kernel.step(0));

  return {
    kernel,
    navigation,
    agent,
    rescan() {
      scanSemanticGroups();
      applyFrame(kernel.step(0));
    },
    flipMove(el, mutateDomFn, flipOpts) {
      flipElement(el, mutateDomFn, flipOpts);
      scanSemanticGroups();
      applyFrame(kernel.step(0));
    },
    setModalGroup(gid) {
      kernel.setModal(gid);
      wake();
    },
    setTheme(nextTheme) {
      themeId = nextTheme === "paper" || nextTheme === THEME_ARCHIVAL_PAPER ? THEME_ARCHIVAL_PAPER : THEME_OBSIDIAN;
      kernel.setTheme(themeId);
      wake();
    },
    wake,
    destroy() {
      cancelled = true;
      navigation?.destroy();
      if (rafId) cancelAnimationFrame(rafId);
      if (moRafId && typeof cancelAnimationFrame === "function") cancelAnimationFrame(moRafId);
      setPressedDomElement(null);
      ro?.disconnect();
      mo?.disconnect();
      io?.disconnect();
      root.removeEventListener("pointermove", onPointerMove);
      root.removeEventListener("pointerdown", onPointerDown);
      if (typeof window !== "undefined") {
        window.removeEventListener("pointerup", onPointerUp);
        window.removeEventListener("resize", onWindowResize);
      }
      root.removeEventListener("pointercancel", onPointerCancel);
      root.removeEventListener("focusin", onFocusIn);
      root.removeEventListener("focusout", onFocusOut);
      window.removeEventListener("keydown", onKeyDown);
      gpuStage?.destroy();
      if (root?.dataset) delete root.dataset.rabbitBackend;
      kernel.destroy();
      domMap.clear();
      actionMap.clear();
    },
  };
}
