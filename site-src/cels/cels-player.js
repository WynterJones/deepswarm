/**
 * <cels-player> — Lightweight Bloodlang WASM motion, interactive video & mini-app player.
 * Drives `cels-runtime.wasm` (Blood `pkg/timeline` + `pkg/motion` springs + 16 spring channels)
 * with zero third-party dependencies, off-screen auto-pause, reduced-motion support,
 * touch-first direct manipulation, and accessible keyboard controls.
 */

const wasmCache = new Map();
const CHANNEL_FLOATS = 32; // 16 channels * [value, velocity]

async function loadCelsWasm(wasmUrl) {
  let promise = wasmCache.get(wasmUrl);
  if (!promise) {
    promise = fetch(wasmUrl)
      .then((res) => {
        if (!res.ok) throw new Error(`Failed to fetch ${wasmUrl} (${res.status})`);
        return res.arrayBuffer();
      })
      .then(async (buf) => {
        const { instance } = await WebAssembly.instantiate(buf, {});
        if (typeof instance.exports.__wasm_call_ctors === "function") {
          instance.exports.__wasm_call_ctors();
        }
        return { exports: instance.exports, byteLength: buf.byteLength };
      });
    wasmCache.set(wasmUrl, promise);
  }
  return promise;
}

function rgbaCss(packed) {
  const r = (packed >>> 24) & 0xff;
  const g = (packed >>> 16) & 0xff;
  const b = (packed >>> 8) & 0xff;
  const a = (packed & 0xff) / 255;
  return `rgba(${r},${g},${b},${a.toFixed(4)})`;
}

function parseHexRgba(str) {
  if (!str || str === "transparent") return 0;
  const s = str.startsWith("#") ? str.slice(1) : str;
  if (s.length === 6) return ((parseInt(s, 16) << 8) | 0xff) >>> 0;
  if (s.length === 8) return parseInt(s, 16) >>> 0;
  return 0;
}

export class CelsPlayerElement extends HTMLElement {
  static get observedAttributes() {
    return ["src", "wasm", "poster", "label"];
  }

  constructor() {
    super();
    this.attachShadow({ mode: "open" });
    this._handle = 0n;
    this._wasm = null;
    this._wasmBytes = 0;
    this._scene = null;
    this._images = new Map();
    this._outPtr = 0;
    this._outFloats = 0;
    this._chPtr = 0;
    this._chArr = new Float32Array(CHANNEL_FLOATS);
    this._raf = 0;
    this._lastTs = 0;
    this._destroyed = false;
    this._inView = true;
    this._lastEmittedSelected = -2;
    this._lastEmittedHovered = -2;
    this._a11yButtons = new Map();
    this._app = null;
    this._dragPid = null;
    this._ptr = { x: 0, y: 0, vx: 0, vy: 0, t: 0, down: false };
    this._reducedMotion = window.matchMedia?.("(prefers-reduced-motion: reduce)")?.matches ?? false;

    this.shadowRoot.innerHTML = `
      <style>
        :host {
          display: block;
          position: relative;
          width: 100%;
          user-select: none;
          -webkit-user-select: none;
          touch-action: manipulation;
        }
        .stage {
          position: relative;
          width: 100%;
          height: auto;
        }
        .poster {
          display: block;
          width: 100%;
          height: auto;
          transition: opacity 0.16s ease;
        }
        .poster.hidden {
          opacity: 0;
          pointer-events: none;
          position: absolute;
          inset: 0;
        }
        canvas {
          position: absolute;
          inset: 0;
          display: block;
          width: 100%;
          height: 100%;
          opacity: 0;
          transition: opacity 0.16s ease;
        }
        canvas.ready {
          opacity: 1;
        }
        .hotspots {
          position: absolute;
          inset: 0;
          pointer-events: none;
        }
        .hotspot {
          position: absolute;
          transform: translate(-50%, -50%);
          background: transparent;
          border: 0;
          border-radius: 14px;
          padding: 0;
          margin: 0;
          pointer-events: none;
          cursor: pointer;
        }
        .hotspot:focus-visible {
          outline: 3px solid #ffb800;
          outline-offset: 2px;
          box-shadow: 0 0 0 5px #0a0a0c;
        }
        .hotspot.surface:focus-visible {
          outline-offset: -6px;
          outline-color: white;
          box-shadow: inset 0 0 0 8px #111;
        }
        @media (prefers-reduced-motion: reduce) {
          .poster, canvas {
            transition: none;
          }
        }
      </style>
      <div class="stage">
        <img class="poster" alt="" decoding="async">
        <canvas aria-hidden="true"></canvas>
        <div class="hotspots" role="group" aria-label="Interactive animation"></div>
      </div>
    `;

    this._stage = this.shadowRoot.querySelector(".stage");
    this._poster = this.shadowRoot.querySelector(".poster");
    this._canvas = this.shadowRoot.querySelector("canvas");
    this._hotspots = this.shadowRoot.querySelector(".hotspots");
    this._ctx = this._canvas.getContext("2d");

    this._onPointerMove = this._onPointerMove.bind(this);
    this._onPointerLeave = this._onPointerLeave.bind(this);
    this._onPointerDown = this._onPointerDown.bind(this);
    this._onPointerUp = this._onPointerUp.bind(this);
    this._onTick = this._onTick.bind(this);
    this._onResize = this._onResize.bind(this);
    this._onVisChange = this._onVisChange.bind(this);
    this._onContentVis = this._onContentVis.bind(this);
  }

  connectedCallback() {
    this._destroyed = false;
    const poster = this.getAttribute("poster");
    const label = this.getAttribute("label") || "Interactive animation";
    this._hotspots.setAttribute("aria-label", label);
    if (poster) {
      this._poster.src = poster;
      this._poster.alt = label;
    } else {
      this._poster.classList.add("hidden");
    }
    this._canvas.addEventListener("pointermove", this._onPointerMove);
    this._canvas.addEventListener("pointercancel", this._onPointerLeave);
    this._canvas.addEventListener("pointerleave", this._onPointerLeave);
    this._canvas.addEventListener("pointerdown", this._onPointerDown);
    this._canvas.addEventListener("pointerup", this._onPointerUp);
    document.addEventListener("visibilitychange", this._onVisChange);
    this.addEventListener("contentvisibilityautostatechange", this._onContentVis);
    this._ro = new ResizeObserver(this._onResize);
    this._ro.observe(this);
    if (typeof IntersectionObserver !== "undefined") {
      this._io = new IntersectionObserver(
        (entries) => {
          const vis = entries.some((e) => e.isIntersecting);
          this._setVisible(vis);
        },
        { rootMargin: "140px" }
      );
      this._io.observe(this);
    }
    this._boot();
  }

  disconnectedCallback() {
    this._destroyed = true;
    if (this._raf) cancelAnimationFrame(this._raf);
    this._raf = 0;
    this._bootToken = null;
    this._ro?.disconnect();
    this._io?.disconnect();
    this._canvas.removeEventListener("pointermove", this._onPointerMove);
    this._canvas.removeEventListener("pointercancel", this._onPointerLeave);
    this._canvas.removeEventListener("pointerleave", this._onPointerLeave);
    this._canvas.removeEventListener("pointerdown", this._onPointerDown);
    this._canvas.removeEventListener("pointerup", this._onPointerUp);
    document.removeEventListener("visibilitychange", this._onVisChange);
    this.removeEventListener("contentvisibilityautostatechange", this._onContentVis);
    this._app = null;
    this._freeEngine();
  }

  _setVisible(vis) {
    if (this._inView === vis) return;
    this._inView = vis;
    if (!vis) {
      if (this._raf) {
        cancelAnimationFrame(this._raf);
        this._raf = 0;
      }
    } else if (this._handle && !document.hidden) {
      this._lastTs = performance.now();
      this._wake();
    }
  }

  _onVisChange() {
    if (document.hidden) {
      if (this._raf) {
        cancelAnimationFrame(this._raf);
        this._raf = 0;
      }
    } else if (this._inView && this._handle) {
      this._lastTs = performance.now();
      this._wake();
    }
  }

  _onContentVis(ev) {
    this._setVisible(!ev.skipped);
  }

  _freeEngine() {
    if (this._wasm && this._outPtr) {
      this._wasm.blood_free(this._outPtr, this._outFloats * 4);
      this._outPtr = 0;
    }
    if (this._wasm && this._chPtr) {
      this._wasm.blood_free(this._chPtr, CHANNEL_FLOATS * 4);
      this._chPtr = 0;
    }
    if (this._wasm && this._handle) {
      this._wasm.cels_destroy(this._handle);
      this._handle = 0n;
    }
  }

  _makeAppApi() {
    const self = this;
    return {
      get reducedMotion() { return self._reducedMotion; },
      get width() { return self._scene?.width || 640; },
      get height() { return self._scene?.height || 400; },
      set(idx, target, preset = 1) {
        if (!self._handle) return;
        if (self._reducedMotion) {
          self._wasm.cels_channel_snap?.(self._handle, idx, target);
        } else {
          self._wasm.cels_channel_set?.(self._handle, idx, target, preset);
        }
        self._wake();
      },
      snap(idx, val) {
        if (!self._handle) return;
        self._wasm.cels_channel_snap?.(self._handle, idx, val);
        self._chArr[idx * 2] = val;
        self._chArr[idx * 2 + 1] = 0;
        self._wake();
      },
      kick(idx, vel) {
        if (!self._handle || self._reducedMotion) return;
        self._wasm.cels_channel_kick?.(self._handle, idx, vel);
        self._wake();
      },
      ch(idx) {
        return self._chArr[idx * 2] || 0;
      },
      vel(idx) {
        return self._chArr[idx * 2 + 1] || 0;
      },
      seek(ms) {
        self.seek(ms);
      },
      setPlaying(playing) {
        if (!self._handle) return;
        self._wasm.cels_set_playing?.(self._handle, playing ? 1 : 0);
        self._wake();
      },
      setRate(rate) {
        if (!self._handle) return;
        self._wasm.cels_set_rate?.(self._handle, rate);
        self._wake();
      },
      time() {
        return self._wasm?.cels_time_ms ? self._wasm.cels_time_ms(self._handle) : 0;
      },
      wake() {
        self._wake();
      },
      setCursor(cur) {
        self._canvas.style.cursor = cur || "default";
      },
      emit(event, label, value = null, selected = true) {
        self.dispatchEvent(
          new CustomEvent("cels-select", {
            bubbles: true,
            composed: true,
            detail: { index: 0, selected, nodeId: event, event, label, value },
          })
        );
        self.dispatchEvent(
          new CustomEvent("cels-change", {
            bubbles: true,
            composed: true,
            detail: { id: self._scene?.id || "", event, label, value },
          })
        );
      },
      syncControls(controls) {
        self._syncAppControls(controls);
      },
    };
  }

  async _boot() {
    const token = this._bootToken = Symbol();
    const srcUrl = this.getAttribute("src");
    const wasmUrl = this.getAttribute("wasm") || "/cels/cels-runtime.wasm";
    if (!srcUrl) return;

    try {
      const [wasmMod, sceneRes] = await Promise.all([
        loadCelsWasm(wasmUrl),
        fetch(srcUrl),
      ]);
      if (this._destroyed) return;
      if (!sceneRes.ok) throw new Error(`Failed to fetch ${srcUrl} (${sceneRes.status})`);

      const sceneBuf = new Uint8Array(await sceneRes.arrayBuffer());
      const sceneJson = JSON.parse(new TextDecoder().decode(sceneBuf));
      const [effects, apps] = await Promise.all([
        sceneJson.effects ? import("./cels-effects.js?v=5") : null,
        sceneJson.app ? import("./cels-apps.js?v=5") : null,
      ]);
      if (this._bootToken !== token) return;
      this._effects = effects;
      this._images.clear();
      this._scene = sceneJson;
      this._wasm = wasmMod.exports;
      this._wasmBytes = wasmMod.byteLength;

      if (sceneJson.app?.touch) {
        this.style.touchAction = sceneJson.app.touch;
        this._canvas.style.touchAction = sceneJson.app.touch;
      }

      // Resolve relative asset URLs against the scene JSON URL
      const base = new URL(sceneRes.url);
      const imageLoads = [];
      for (const node of sceneJson.nodes || []) {
        if ((node.kind === "image" || !node.kind) && node.asset && !this._images.has(node.asset)) {
          const url = new URL(node.asset, base).href;
          const img = new Image();
          img.decoding = "async";
          const p = new Promise((resolve, reject) => {
            img.onload = () => resolve();
            img.onerror = () => reject(new Error("Image unavailable: " + node.asset));
          });
          img.src = url;
          this._images.set(node.asset, img);
          imageLoads.push(p);
        }
      }

      await Promise.all(imageLoads);
      if (this._bootToken !== token) return;

      // Instantiate Blood Engine inside WASM linear memory
      const inPtr = this._wasm.blood_alloc(sceneBuf.length, 16) >>> 0;
      new Uint8Array(this._wasm.memory.buffer, inPtr, sceneBuf.length).set(sceneBuf);
      this._handle = this._wasm.cels_create(inPtr, sceneBuf.length);
      this._wasm.blood_free(inPtr, sceneBuf.length);
      if (!this._handle) throw new Error("Blood cels_create failed to parse scene");

      const count = this._wasm.cels_node_count(this._handle);
      const stride = this._wasm.cels_node_stride();
      this._outFloats = count * stride;
      this._outPtr = this._wasm.blood_alloc(this._outFloats * 4, 16) >>> 0;
      if (typeof this._wasm.cels_copy_channels === "function") {
        this._chPtr = this._wasm.blood_alloc(CHANNEL_FLOATS * 4, 16) >>> 0;
      }

      if (this._reducedMotion) {
        const posterMs = Number(sceneJson.poster_ms ?? sceneJson.duration_ms ?? 0);
        this._wasm.cels_reset(this._handle, posterMs, 0);
      }

      this._stage.style.aspectRatio = `${sceneJson.width} / ${sceneJson.height}`;

      if (apps && sceneJson.app) {
        this._app = apps.createApp(sceneJson, this._makeAppApi());
      } else {
        this._app = null;
        this._buildA11yHotspots();
      }

      this._onResize();
      this._wasm.cels_step(this._handle, 0);
      this._readChannels();
      this._app?.step?.(0, this._chArr);
      this._draw();
      this._canvas.classList.add("ready");
      this._poster.setAttribute("aria-hidden", "true");
      this._poster.classList.add("hidden");

      this.dispatchEvent(
        new CustomEvent("cels-ready", {
          bubbles: true,
          composed: true,
          detail: {
            width: sceneJson.width,
            height: sceneJson.height,
            nodeCount: count,
            wasmBytes: this._wasmBytes,
            selectedIndex: this._wasm.cels_selected_index(this._handle),
          },
        })
      );

      this._wake();
    } catch (err) {
      if (this._bootToken !== token) return;
      this._freeEngine();
      this.dispatchEvent(
        new CustomEvent("cels-error", {
          bubbles: true,
          composed: true,
          detail: { message: err instanceof Error ? err.message : String(err) },
        })
      );
    }
  }

  _readChannels() {
    if (!this._wasm || !this._handle || !this._chPtr || !this._wasm.cels_copy_channels) return;
    const n = this._wasm.cels_copy_channels(this._handle, this._chPtr, CHANNEL_FLOATS);
    const view = new Float32Array(this._wasm.memory.buffer, this._chPtr, n);
    this._chArr.set(view);
  }

  _syncAppControls(controls) {
    if (!this._scene) return;
    const w = this._scene.width;
    const h = this._scene.height;
    const keep = new Set();
    for (const c of controls) {
      keep.add(c.id);
      let btn = this._a11yButtons.get(c.id);
      if (!btn) {
        btn = document.createElement("button");
        btn.type = "button";
        btn.className = "hotspot";
        btn.addEventListener("click", () => {
          btn._ctrl?.onActivate?.();
          this._wake();
        });
        btn.addEventListener("keydown", (ev) => {
          if (ev.key === "ArrowRight" || ev.key === "ArrowUp") {
            if (btn._ctrl?.onStep) {
              ev.preventDefault();
              btn._ctrl.onStep(1);
              this._wake();
            }
          } else if (ev.key === "ArrowLeft" || ev.key === "ArrowDown") {
            if (btn._ctrl?.onStep) {
              ev.preventDefault();
              btn._ctrl.onStep(-1);
              this._wake();
            }
          }
        });
        this._hotspots.appendChild(btn);
        this._a11yButtons.set(c.id, btn);
      }
      btn._ctrl = c;
      btn.setAttribute("aria-label", c.label);
      if (c.pressed !== undefined) btn.setAttribute("aria-pressed", c.pressed ? "true" : "false");
      else btn.removeAttribute("aria-pressed");
      btn.style.left = `${(c.x / w) * 100}%`;
      btn.style.top = `${(c.y / h) * 100}%`;
      btn.style.width = `${(c.w / w) * 100}%`;
      btn.style.height = `${(c.h / h) * 100}%`;
    }
    for (const [id, btn] of this._a11yButtons.entries()) {
      if (!keep.has(id)) {
        btn.remove();
        this._a11yButtons.delete(id);
      }
    }
  }

  _buildA11yHotspots() {
    this._hotspots.innerHTML = "";
    this._a11yButtons.clear();
    const nodes = this._scene?.nodes || [];
    nodes.forEach((node, idx) => {
      if (!node.interact?.clickable) return;
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = node.effect ? "hotspot surface" : "hotspot";
      const label = node.interact.label || node.id;
      btn.setAttribute("aria-label", label);
      btn.setAttribute("aria-pressed", "false");
      btn.addEventListener("click", () => {
        const cur = this._wasm.cels_selected_index(this._handle);
        const next = cur === idx ? -1 : idx;
        this.selectIndex(next);
      });
      this._hotspots.appendChild(btn);
      this._a11yButtons.set(idx, btn);
    });
  }

  _syncA11yHotspots(arr, stride) {
    if (!this._scene || !this._a11yButtons.size || this._app) return;
    const w = this._scene.width;
    const h = this._scene.height;
    for (const [idx, btn] of this._a11yButtons.entries()) {
      const off = idx * stride;
      const nx = arr[off];
      const ny = arr[off + 1];
      const nw = arr[off + 2] * arr[off + 4];
      const nh = arr[off + 3] * arr[off + 5];
      const sel = arr[off + 10] > 0.5;
      if (this._scene.nodes[idx].effect) {
        Object.assign(btn.style, { left: "50%", top: "50%", width: "100%", height: "100%" });
        btn.setAttribute("aria-pressed", String(sel));
        continue;
      }
      btn.style.left = `${(nx / w) * 100}%`;
      btn.style.top = `${(ny / h) * 100}%`;
      btn.style.width = `${(nw / w) * 100}%`;
      btn.style.height = `${(nh / h) * 100}%`;
      btn.setAttribute("aria-pressed", sel ? "true" : "false");
    }
  }

  _onResize() {
    if (!this._scene) return;
    const rect = this._canvas.getBoundingClientRect();
    if (!rect.width || !rect.height) return;
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    const cw = Math.max(1, Math.round(rect.width * dpr));
    const ch = Math.max(1, Math.round(rect.height * dpr));
    if (this._canvas.width !== cw || this._canvas.height !== ch) {
      this._canvas.width = cw;
      this._canvas.height = ch;
      if (this._handle) this._draw();
    }
  }

  _toCanvasCoords(ev) {
    const rect = this._canvas.getBoundingClientRect();
    const x = ((ev.clientX - rect.left) / rect.width) * this._scene.width;
    const y = ((ev.clientY - rect.top) / rect.height) * this._scene.height;
    return [x, y];
  }

  _updateVelocity(x, y) {
    const now = performance.now();
    const dt = Math.max(now - this._ptr.t, 4) / 1000;
    const ivx = (x - this._ptr.x) / dt;
    const ivy = (y - this._ptr.y) / dt;
    this._ptr.vx = this._ptr.vx * 0.45 + ivx * 0.55;
    this._ptr.vy = this._ptr.vy * 0.45 + ivy * 0.55;
    this._ptr.x = x;
    this._ptr.y = y;
    this._ptr.t = now;
  }

  _onPointerMove(ev) {
    if (!this._handle || !this._scene) return;
    const [x, y] = this._toCanvasCoords(ev);
    if (this._app) {
      this._updateVelocity(x, y);
      this._app.onMove?.(x, y, this._ptr.vx, this._ptr.vy, ev);
      this._wake();
      return;
    }
    this._wasm.cels_pointer_move(this._handle, x, y);
    const hov = this._wasm.cels_hovered_index(this._handle);
    this._canvas.style.cursor = hov >= 0 ? "pointer" : "default";
    if (hov !== this._lastEmittedHovered) {
      this._lastEmittedHovered = hov;
      const node = hov >= 0 ? this._scene.nodes[hov] : null;
      this.dispatchEvent(
        new CustomEvent("cels-hover", {
          bubbles: true,
          composed: true,
          detail: {
            index: hov,
            nodeId: node?.id ?? null,
            event: node?.interact?.event ?? null,
            label: node?.interact?.label ?? null,
          },
        })
      );
    }
    this._wake();
  }

  _onPointerLeave(ev) {
    if (!this._handle) return;
    if (this._app) {
      if (this._dragPid !== null && ev?.type === "pointerleave") return;
      this._ptr.down = false;
      this._dragPid = null;
      this._app.onCancel?.();
      this._canvas.style.cursor = "default";
      this._wake();
      return;
    }
    this._wasm.cels_pointer_leave(this._handle);
    this._canvas.style.cursor = "default";
    if (this._lastEmittedHovered !== -1) {
      this._lastEmittedHovered = -1;
      this.dispatchEvent(
        new CustomEvent("cels-hover", {
          bubbles: true,
          composed: true,
          detail: { index: -1, nodeId: null, event: null, label: null },
        })
      );
    }
    this._wake();
  }

  _onPointerDown(ev) {
    if (!this._handle || !this._scene) return;
    const [x, y] = this._toCanvasCoords(ev);
    if (this._app) {
      this._ptr = { x, y, vx: 0, vy: 0, t: performance.now(), down: true };
      const capture = this._app.onDown?.(x, y, ev);
      if (capture) {
        this._dragPid = ev.pointerId;
        try { this._canvas.setPointerCapture(ev.pointerId); } catch {}
      }
      this._wake();
      return;
    }
    this._wasm.cels_pointer_down(this._handle, x, y);
    this._wake();
  }

  _onPointerUp(ev) {
    if (!this._handle || !this._scene) return;
    const [x, y] = this._toCanvasCoords(ev);
    if (this._app) {
      this._ptr.down = false;
      if (this._dragPid !== null) {
        try { this._canvas.releasePointerCapture(this._dragPid); } catch {}
        this._dragPid = null;
      }
      this._app.onUp?.(x, y, this._ptr.vx, this._ptr.vy, ev);
      this._wake();
      return;
    }
    const sel = this._wasm.cels_pointer_up(this._handle, x, y);
    this._emitSelectionIfChanged(sel);
    this._wake();
  }

  _emitSelectionIfChanged(sel) {
    if (sel === this._lastEmittedSelected) return;
    this._lastEmittedSelected = sel;
    const node = sel >= 0 ? this._scene?.nodes?.[sel] : null;
    this.dispatchEvent(
      new CustomEvent("cels-select", {
        bubbles: true,
        composed: true,
        detail: {
          index: sel,
          selected: sel >= 0,
          nodeId: node?.id ?? null,
          event: node?.interact?.event ?? null,
          label: node?.interact?.label ?? null,
        },
      })
    );
  }

  seek(ms) {
    if (!this._handle || !this._wasm?.cels_seek) return;
    this._wasm.cels_seek(this._handle, ms);
    this._wake();
  }

  replay() {
    if (!this._handle || !this._scene) return;
    const startMs = this._reducedMotion ? Number(this._scene.poster_ms ?? this._scene.duration_ms ?? 0) : 0;
    this._wasm.cels_reset(this._handle, startMs, this._reducedMotion ? 0 : 1);
    if (this._app) {
      this._app.reset?.();
      this.dispatchEvent(
        new CustomEvent("cels-select", {
          bubbles: true,
          composed: true,
          detail: { index: -1, selected: false, nodeId: null, event: null, label: null },
        })
      );
      this._wake();
      return;
    }
    this._emitSelectionIfChanged(-1);
    this._wake();
  }

  selectIndex(idx) {
    if (!this._handle) return;
    this._wasm.cels_select_index(this._handle, idx);
    const sel = this._wasm.cels_selected_index(this._handle);
    this._emitSelectionIfChanged(sel);
    this._wake();
  }

  selectByEvent(eventName) {
    if (!this._scene) return;
    const idx = (this._scene.nodes || []).findIndex((n) => n.interact?.event === eventName);
    this.selectIndex(idx);
  }

  clearSelection() {
    this.selectIndex(-1);
  }

  _wake() {
    if (this._raf || this._inTick || this._destroyed || !this._handle || !this._inView || document.hidden) return;
    this._lastTs = performance.now();
    this._raf = requestAnimationFrame(this._onTick);
  }

  _onTick(ts) {
    this._raf = 0;
    if (this._destroyed || !this._handle || !this._inView || document.hidden) return;
    this._inTick = true;
    try {
      const dt = Math.min(Math.max(ts - this._lastTs, 0), 50);
      this._lastTs = ts;
      let active = this._wasm.cels_step(this._handle, dt);
      if (this._reducedMotion) {
        for (let i = 0; active && i < 60; i++) active = this._wasm.cels_step(this._handle, 50);
        active = false;
      }
      this._readChannels();
      let appActive = false;
      if (this._app) {
        appActive = Boolean(this._app.step?.(this._reducedMotion ? 0 : dt, this._chArr));
        if (this._reducedMotion) appActive = false;
      }
      this._draw();
      if (active || appActive) {
        this._raf = requestAnimationFrame(this._onTick);
      }
    } finally {
      this._inTick = false;
    }
  }

  _draw() {
    const ctx = this._ctx;
    const scene = this._scene;
    if (!ctx || !scene || !this._handle) return;

    const cw = this._canvas.width;
    const ch = this._canvas.height;
    const sxCanvas = cw / scene.width;
    const syCanvas = ch / scene.height;

    if (this._app) {
      ctx.save();
      ctx.setTransform(1, 0, 0, 1, 0, 0);
      ctx.clearRect(0, 0, cw, ch);
      ctx.scale(sxCanvas, syCanvas);
      this._app.draw(ctx, this._chArr, scene.width, scene.height);
      ctx.restore();
      return;
    }

    const written = this._wasm.cels_copy_nodes(this._handle, this._outPtr, this._outFloats);
    const arr = new Float32Array(this._wasm.memory.buffer, this._outPtr, written);
    const stride = this._wasm.cels_node_stride();

    ctx.save();
    ctx.setTransform(1, 0, 0, 1, 0, 0);
    ctx.clearRect(0, 0, cw, ch);

    const bg = parseHexRgba(scene.bg);
    if ((bg & 0xff) > 0) {
      ctx.fillStyle = rgbaCss(bg);
      ctx.fillRect(0, 0, cw, ch);
    }

    ctx.scale(sxCanvas, syCanvas);

    let hoveredLabel = null;
    const nodes = scene.nodes || [];

    const signals = this._effects?.signals(nodes, arr, stride);
    for (let i = 0; i < nodes.length; i++) {
      const node = nodes[i];
      const off = i * stride;
      const x = arr[off];
      const y = arr[off + 1];
      const w = arr[off + 2];
      const h = arr[off + 3];
      const sx = arr[off + 4];
      const sy = arr[off + 5];
      const rot = arr[off + 6];
      const opacity = arr[off + 7];
      const visible = arr[off + 8] > 0.5;
      const hovered = arr[off + 9] > 0.5;
      const selected = arr[off + 10] > 0.5;
      const selectGlow = arr[off + 11];

      // A web-only "when" layer has zero base opacity in native frames.
      if (!visible && !(node.when && signals?.get(node.when) > 0.001)) continue;

      ctx.save();
      ctx.globalAlpha = opacity;
      ctx.translate(x, y);
      if (signals) this._effects.transform(ctx, node, signals);
      if (rot !== 0) ctx.rotate((rot * Math.PI) / 180);
      ctx.scale(sx, sy);

      // Selection ring behind clicked small craft graphic
      if (!scene.effects && selectGlow > 0.02) {
        const ringR = Math.max(w, h) * 0.55;
        ctx.save();
        ctx.globalAlpha = selectGlow;
        ctx.beginPath();
        ctx.arc(0, 0, ringR, 0, Math.PI * 2);
        ctx.fillStyle = "#16150F";
        ctx.fill();
        ctx.lineWidth = 6;
        ctx.strokeStyle = "#FFFFFF";
        ctx.stroke();
        ctx.restore();
      }

      if (signals && (node.fit || node.arc)) {
        this._effects.detail(ctx, node);
      } else if (node.effect && signals && this._effects.paint(ctx, node, x, y, selectGlow, sx, this._images.get(node.asset))) {
        // The image asset doubles as a WebGL fallback and a native Cels texture.
      } else if (node.kind === "ellipse") {
        const fill = parseHexRgba(node.fill);
        if ((fill & 0xff) > 0) {
          ctx.beginPath();
          ctx.ellipse(0, 0, w * 0.5, h * 0.5, 0, 0, Math.PI * 2);
          ctx.fillStyle = rgbaCss(fill);
          ctx.fill();
        }
      } else if (node.kind === "rect") {
        const fill = parseHexRgba(node.highlight && hovered && !selected ? "#FFFFFF13" : node.fill);
        const stroke = parseHexRgba(node.stroke);
        const r = Math.min(node.radius || 0, Math.min(w, h) * 0.5);
        ctx.beginPath();
        ctx.roundRect(-w * 0.5, -h * 0.5, w, h, r);
        if ((fill & 0xff) > 0) {
          ctx.fillStyle = rgbaCss(fill);
          ctx.fill();
        }
        if ((stroke & 0xff) > 0 && node.stroke_w > 0) {
          ctx.lineWidth = node.stroke_w;
          ctx.strokeStyle = rgbaCss(stroke);
          ctx.stroke();
        }
      } else if (node.kind === "text" && node.text) {
        const fill = parseHexRgba(node.fill || node.color || "#16150F");
        const fontSize = Number(node.font_size || 48);
        const lineHeight = Number(node.line_height || fontSize * 1.18);
        const weight = fontSize >= 40 ? 800 : 600;
        ctx.fillStyle = rgbaCss(fill);
        ctx.font = `${weight} ${fontSize}px Archivo, system-ui, sans-serif`;
        ctx.textAlign = node.align || "left";
        ctx.textBaseline = "top";
        const drawX = node.align === "center" ? 0 : node.align === "right" ? w * 0.5 : -w * 0.5;
        let drawY = -h * 0.5;
        for (const para of String(node.text).split("\n")) {
          const words = para.split(" ");
          let line = "";
          for (const word of words) {
            const test = line ? `${line} ${word}` : word;
            if (line && ctx.measureText(test).width > w) {
              ctx.fillText(line, drawX, drawY);
              drawY += lineHeight;
              line = word;
            } else {
              line = test;
            }
          }
          if (line) {
            ctx.fillText(line, drawX, drawY);
            drawY += lineHeight;
          }
        }
      } else {
        const img = this._images.get(node.asset);
        if (img && img.complete && img.naturalWidth > 0) {
          const srcAspect = img.naturalWidth / img.naturalHeight;
          const dstAspect = w / h;
          const fw = srcAspect > dstAspect ? w : h * srcAspect;
          const fh = srcAspect > dstAspect ? w / srcAspect : h;
          ctx.drawImage(img, -fw * 0.5, -fh * 0.5, fw, fh);
        }
      }
      ctx.restore();

      if (scene.tooltips !== false && (hovered || selected) && node.interact?.label) {
        hoveredLabel = {
          text: node.interact.label,
          x,
          y: y - (h * sy) * 0.58 - 24,
          selected,
        };
      }
    }

    // Draw crisp ink tooltip pill above hovered/selected small graphic
    if (hoveredLabel) {
      ctx.save();
      ctx.font = scene.effects ? "700 26px system-ui" : "700 22px Archivo, system-ui, sans-serif";
      const metrics = ctx.measureText(hoveredLabel.text);
      const pw = metrics.width + 32;
      const ph = 40;
      const px = Math.min(Math.max(hoveredLabel.x, pw * 0.5 + 16), scene.width - pw * 0.5 - 16);
      const py = Math.max(hoveredLabel.y, ph * 0.5 + 12);

      ctx.beginPath();
      ctx.roundRect(px - pw * 0.5, py - ph * 0.5, pw, ph, 20);
      ctx.fillStyle = "#16150F";
      ctx.fill();
      ctx.lineWidth = 2.5;
      ctx.strokeStyle = hoveredLabel.selected ? "#FFFFFF" : "#FFC81A";
      ctx.stroke();

      ctx.fillStyle = hoveredLabel.selected ? "#FFC81A" : "#FFFFFF";
      ctx.textAlign = "center";
      ctx.textBaseline = "middle";
      ctx.fillText(hoveredLabel.text, px, py + 1);
      ctx.restore();
    }

    ctx.restore();
    this._syncA11yHotspots(arr, stride);
  }
}

if (!customElements.get("cels-player")) {
  customElements.define("cels-player", CelsPlayerElement);
}
