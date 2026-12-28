(() => {
  const MODES = {
    normal: { workers: 4,  budgetNum: 0.25, retries: 2, reasoning: "low", desc: "Supervisor default: 4 focused workers with reasoning low and a tight spend cap." },
    turbo:  { workers: 12, budgetNum: 0.75, retries: 2, reasoning: "off", desc: "Fast parallel fan-out for drafts, docs, extractions, and multi-lens audits." },
    insane: { workers: 32, budgetNum: 1.50, retries: 2, reasoning: "off", desc: "High-throughput batch wave for independent specs, styles, and test sweeps." },
    army:   { workers: 64, budgetNum: 3.00, retries: 3, reasoning: "off", desc: "Max parallel wave: strictly requires disjoint file scopes and gate_cmd on every task." }
  };

  const INSTALLS = {
    npm: {
      cmd: "npm install -g deepswarm && deepswarm skill --install",
      note: "Installs the native Go + Bloodlang binary for your OS via npm and wires the skill into Claude Code, Codex, and Antigravity."
    },
    shell: {
      cmd: "curl -fsSL https://deepswarm.wynter.ai/install.sh | sh",
      note: "Detects macOS or Linux (ARM64 & x64), verifies the release archive checksum, and installs into ~/.local/bin."
    },
    go: {
      cmd: "go install github.com/WynterJones/deepswarm/cmd/deepswarm@latest",
      note: "Builds directly from the public GitHub module with zero external Go dependencies (Go 1.24+)."
    },
    source: {
      cmd: "git clone https://github.com/WynterJones/deepswarm.git && cd deepswarm && just install",
      note: "Builds deepswarm plus the companion Bloodlang deepswarm-plan-check binary when blood is on PATH."
    }
  };

  const reduced = matchMedia("(prefers-reduced-motion: reduce)").matches;

  // Header overhanging sticker logo tuck on scroll
  const head = document.querySelector(".head");
  function syncHeader() {
    if (!head) return;
    head.classList.toggle("is-scrolled", window.scrollY > 36);
  }
  window.addEventListener("scroll", syncHeader, { passive: true });
  syncHeader();

  // Centered black closable toast (4.5s auto-dismiss, pause on hover, Esc dismiss)
  const toast = document.getElementById("toast");
  const toastMsg = document.getElementById("toast-msg");
  const toastClose = document.getElementById("toast-close");
  let toastTimer = null;

  function hideToast() {
    if (!toast) return;
    clearTimeout(toastTimer);
    toast.hidden = true;
  }
  function scheduleToastHide() {
    clearTimeout(toastTimer);
    toastTimer = setTimeout(hideToast, 4500);
  }
  function showToast(text) {
    if (!toast || !toastMsg) return;
    toastMsg.textContent = text;
    toast.hidden = false;
    scheduleToastHide();
  }
  if (toast) {
    toast.addEventListener("pointerenter", () => clearTimeout(toastTimer));
    toast.addEventListener("pointerleave", scheduleToastHide);
  }
  if (toastClose) {
    toastClose.addEventListener("click", hideToast);
  }
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && toast && !toast.hidden) hideToast();
  });

  document.addEventListener("click", async (e) => {
    const btn = e.target.closest("[data-copy]");
    if (!btn) return;
    const text = btn.getAttribute("data-copy") || "";
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      const ta = Object.assign(document.createElement("textarea"), { value: text, readOnly: true });
      ta.style.cssText = "position:fixed;opacity:0";
      document.body.appendChild(ta);
      ta.select();
      document.execCommand("copy");
      ta.remove();
    }
    const prev = btn.textContent;
    btn.textContent = "Copied";
    setTimeout(() => { btn.textContent = prev; }, 1400);
    showToast("Command copied to clipboard");
  });

  // Tabular kinetic counter interpolation for mode switcher
  const dotsWrap = document.getElementById("m-dots");
  if (dotsWrap) {
    for (let i = 0; i < 64; i++) dotsWrap.appendChild(document.createElement("i"));
  }

  let selectedWorkers = 4;
  let currentWorkersVal = 4;
  let currentBudgetVal = 0.25;
  let counterRaf = null;

  function animateCounters(targetWorkers, targetBudget) {
    const wEl = document.getElementById("m-workers");
    const bEl = document.getElementById("m-budget");
    if (reduced || !wEl || !bEl) {
      currentWorkersVal = targetWorkers;
      currentBudgetVal = targetBudget;
      if (wEl) wEl.textContent = String(targetWorkers);
      if (bEl) bEl.textContent = `$${targetBudget.toFixed(2)}`;
      return;
    }
    cancelAnimationFrame(counterRaf);
    const startW = currentWorkersVal;
    const startB = currentBudgetVal;
    const t0 = performance.now();
    const dur = 240;
    function step(now) {
      const k = Math.min(1, (now - t0) / dur);
      const ease = 1 - Math.pow(1 - k, 3);
      currentWorkersVal = Math.round(startW + (targetWorkers - startW) * ease);
      currentBudgetVal = startB + (targetBudget - startB) * ease;
      wEl.textContent = String(currentWorkersVal);
      bEl.textContent = `$${currentBudgetVal.toFixed(2)}`;
      if (k < 1) counterRaf = requestAnimationFrame(step);
    }
    counterRaf = requestAnimationFrame(step);
  }

  function applyMode(name, initial = false) {
    const m = MODES[name] || MODES.normal;
    selectedWorkers = m.workers;
    document.querySelectorAll(".mode-tab").forEach((t) => {
      const on = t.dataset.mode === name;
      t.classList.toggle("is-active", on);
      t.setAttribute("aria-selected", String(on));
    });

    const set = (id, v) => { const el = document.getElementById(id); if (el) el.textContent = v; };
    if (initial) {
      set("m-workers", String(m.workers));
      set("m-budget", `$${m.budgetNum.toFixed(2)}`);
      currentWorkersVal = m.workers;
      currentBudgetVal = m.budgetNum;
    } else {
      animateCounters(m.workers, m.budgetNum);
    }
    set("m-retries", String(m.retries));
    set("m-reason", m.reasoning);

    const descEl = document.getElementById("m-desc");
    if (descEl) {
      if (!initial && !reduced) {
        descEl.classList.add("is-morphing");
        setTimeout(() => {
          descEl.textContent = m.desc;
          descEl.classList.remove("is-morphing");
        }, 90);
      } else {
        descEl.textContent = m.desc;
      }
    }

    const cmd = `deepswarm plan --mode ${name} --out job.json && deepswarm run --spec job.json`;
    set("m-cmd", cmd);
    const copyBtn = document.getElementById("m-copy");
    if (copyBtn) copyBtn.setAttribute("data-copy", cmd);

    if (dotsWrap) {
      [...dotsWrap.children].forEach((el, idx) => {
        el.style.transitionDelay = reduced ? "0ms" : `${(idx % 16) * 10}ms`;
        el.classList.toggle("on", idx < m.workers);
      });
    }
  }
  document.querySelectorAll(".mode-tab").forEach((tab) => {
    tab.addEventListener("click", () => applyMode(tab.dataset.mode));
  });
  applyMode("normal", true);

  // Install method switcher with crisp typographic command crossfade
  function applyInstall(kind) {
    const item = INSTALLS[kind] || INSTALLS.npm;
    document.querySelectorAll(".install-tab").forEach((t) => {
      const on = t.dataset.install === kind;
      t.classList.toggle("is-active", on);
      t.setAttribute("aria-selected", String(on));
    });
    const codeEl = document.getElementById("i-cmd");
    const noteEl = document.getElementById("i-note");
    const copyEl = document.getElementById("i-copy");
    if (copyEl) copyEl.setAttribute("data-copy", item.cmd);
    if (noteEl) noteEl.textContent = item.note;
    if (codeEl) {
      if (reduced) {
        codeEl.textContent = item.cmd;
      } else {
        codeEl.classList.add("is-swapping");
        setTimeout(() => {
          codeEl.textContent = item.cmd;
          codeEl.classList.remove("is-swapping");
        }, 85);
      }
    }
  }
  document.querySelectorAll(".install-tab").forEach((tab) => {
    tab.addEventListener("click", () => applyInstall(tab.dataset.install));
  });

  // Scroll narrative canvas (60fps Zen Enso -> parallel ink streams -> Torii gate)
  const canvas = document.getElementById("zen-canvas");
  const track = document.querySelector(".narrative-track");
  const beats = [...document.querySelectorAll(".beat")];
  const hudAct = document.getElementById("hud-act");
  const hudLabel = document.getElementById("hud-label");
  const hudCost = document.getElementById("hud-cost");
  const hudWorkers = document.getElementById("hud-workers");
  const hudGate = document.getElementById("hud-gate");
  const hudBar = document.getElementById("hud-progress");

  const ACTS = [
    { label: "THE BOTTLENECK", cost: "$$$",          workers: "1 frontier agent",     gate: "Serial loop" },
    { label: "PLAN HIGH",      cost: "Canary + KV",  workers: "1 enso planner",       gate: "Disjoint slices" },
    { label: "INK STREAMS",    cost: "$0.0007 / run",workers: "4 → 64 Flash workers", gate: "Pre-call cap" },
    { label: "TORII GATE",     cost: "$0.00 check",  workers: "Blood <1 ms",          gate: "Atomic stage" },
    { label: "PROOF",          cost: "$0.57 total",  workers: "221 specs · 96 blocks",gate: "Stamped PASS" }
  ];

  let progress = 0;
  let smooth = 0;
  let activeBeat = 0;

  function updateScroll() {
    if (!track) return;
    const r = track.getBoundingClientRect();
    const total = Math.max(1, r.height - window.innerHeight * 0.72);
    progress = Math.max(0, Math.min(1, (-r.top + window.innerHeight * 0.18) / total));
    const idx = Math.min(4, Math.floor(progress * 5));
    if (idx !== activeBeat) {
      activeBeat = idx;
      beats.forEach((b, i) => b.classList.toggle("is-active", i === idx));
      const a = ACTS[idx];
      if (hudAct) hudAct.textContent = `0${idx + 1} / 05`;
      if (hudLabel) hudLabel.textContent = a.label;
      if (hudCost) hudCost.textContent = a.cost;
      if (hudWorkers) hudWorkers.textContent = a.workers;
      if (hudGate) hudGate.textContent = a.gate;
    }
    if (hudBar) hudBar.style.width = `${Math.round(8 + progress * 92)}%`;
  }
  window.addEventListener("scroll", updateScroll, { passive: true });
  window.addEventListener("resize", updateScroll, { passive: true });
  updateScroll();

  if (!canvas || !canvas.getContext) return;
  const ctx = canvas.getContext("2d");

  function drawScene(t, p) {
    const w = canvas.width, h = canvas.height;
    ctx.clearRect(0, 0, w, h);

    const bg = ctx.createRadialGradient(w * 0.28, h * 0.5, 40, w * 0.5, h * 0.5, w * 0.78);
    bg.addColorStop(0, "#181a1e");
    bg.addColorStop(1, "#0a0b0d");
    ctx.fillStyle = bg;
    ctx.fillRect(0, 0, w, h);

    // Fine architectural shoji grid + corner registration crosshairs
    ctx.strokeStyle = "rgba(243,237,225,0.036)";
    ctx.lineWidth = 1;
    for (let y = 75; y < h; y += 75) {
      ctx.beginPath(); ctx.moveTo(0, y); ctx.lineTo(w, y); ctx.stroke();
    }
    for (let x = 120; x < w; x += 120) {
      ctx.beginPath(); ctx.moveTo(x, 0); ctx.lineTo(x, h); ctx.stroke();
    }

    const cx = w * (0.5 - Math.min(1, p / 0.32) * 0.28);
    const cy = h * 0.5;
    const gateX = w * 0.78;
    const streamActive = Math.max(0, Math.min(1, (p - 0.22) / 0.26));
    const gateActive = Math.max(0, Math.min(1, (p - 0.38) / 0.14));
    const proofActive = Math.max(0, Math.min(1, (p - 0.72) / 0.2));
    const streamCount = Math.round(4 + streamActive * Math.max(12, Math.min(36, selectedWorkers)) * (0.4 + 0.6 * streamActive));

    if (p < 0.38) {
      const wasteAlpha = Math.max(0, 1 - p / 0.38);
      for (let k = 0; k < 3; k++) {
        const rr = 66 + ((t * 28 + k * 42) % 126);
        ctx.strokeStyle = `rgba(212,173,104,${(wasteAlpha * (1 - (rr - 66) / 126) * 0.55).toFixed(3)})`;
        ctx.lineWidth = 1.6;
        ctx.beginPath(); ctx.arc(cx, cy, rr, 0, Math.PI * 2); ctx.stroke();
      }
    }

    if (streamActive > 0.01) {
      for (let i = 0; i < streamCount; i++) {
        const norm = streamCount === 1 ? 0 : (i / (streamCount - 1)) * 2 - 1;
        const spread = 165 * streamActive;
        const yMid = cy + norm * spread;
        const yGate = cy + norm * (52 + (1 - gateActive) * 80);
        const rejected = gateActive > 0.35 && (i % 9 === 4);
        const endX = rejected ? gateX - 6 : gateX + (w - gateX) * Math.max(0.15, proofActive * 1.15);

        ctx.beginPath();
        ctx.moveTo(cx + 68, cy + norm * 34);
        ctx.bezierCurveTo(cx + 180, yMid, gateX - 110, yGate, gateX, yGate);
        if (!rejected) {
          ctx.lineTo(endX, cy + norm * (proofActive > 0.2 ? 24 : 52));
        }
        ctx.strokeStyle = rejected
          ? `rgba(218,73,56,${(0.78 * gateActive).toFixed(3)})`
          : proofActive > 0.3
            ? `rgba(146,163,138,${(0.34 + 0.36 * (1 - Math.abs(norm))).toFixed(3)})`
            : `rgba(243,237,225,${(0.20 + 0.36 * (1 - Math.abs(norm))).toFixed(3)})`;
        ctx.lineWidth = Math.abs(norm) < 0.25 ? 1.8 : 1.1;
        ctx.stroke();

        const ph = (t * (0.45 + (i % 5) * 0.07) + i * 0.13) % 1;
        const bx = cx + 68 + (endX - (cx + 68)) * ph;
        const t2 = Math.min(1, Math.max(0, (bx - (cx + 68)) / Math.max(1, gateX - (cx + 68))));
        const by = cy + norm * (34 * (1 - t2) + (yGate - cy) / (norm || 1) * t2);
        if (rejected && bx > gateX - 24) {
          ctx.fillStyle = "rgba(218,73,56,0.92)";
          ctx.beginPath(); ctx.arc(gateX - 10, yGate, 3.2, 0, Math.PI * 2); ctx.fill();
        } else {
          ctx.fillStyle = proofActive > 0.4 ? "#92a38a" : (i % 4 === 0 ? "#d4ad68" : "#f3ede1");
          ctx.beginPath(); ctx.arc(bx, bx > gateX ? cy + norm * (proofActive > 0.2 ? 24 : 52) : by, 2.3, 0, Math.PI * 2); ctx.fill();
        }
      }
    }

    const ensoR = 68 + (1 - Math.min(1, p / 0.3)) * 12;
    ctx.save();
    ctx.translate(cx, cy);
    ctx.rotate(-0.2 + p * 0.6);
    ctx.strokeStyle = "#f3ede1";
    ctx.lineCap = "round";
    ctx.lineWidth = 10;
    ctx.beginPath(); ctx.arc(0, 0, ensoR, 0.22, Math.PI * 1.92); ctx.stroke();
    ctx.strokeStyle = "rgba(243,237,225,0.34)";
    ctx.lineWidth = 2.5;
    ctx.beginPath(); ctx.arc(0, 0, ensoR + 10, 0.6, Math.PI * 1.65); ctx.stroke();
    ctx.restore();

    if (p > 0.16 && p < 0.68) {
      const sliceA = Math.min(1, (p - 0.16) / 0.14);
      ctx.strokeStyle = `rgba(212,173,104,${(sliceA * 0.85).toFixed(3)})`;
      ctx.lineWidth = 1.6;
      for (let s = 0; s < 4; s++) {
        const ang = (s * Math.PI) / 2 + 0.4;
        ctx.beginPath();
        ctx.moveTo(cx + Math.cos(ang) * 18, cy + Math.sin(ang) * 18);
        ctx.lineTo(cx + Math.cos(ang) * 44, cy + Math.sin(ang) * 44);
        ctx.stroke();
      }
    }

    if (gateActive > 0.02) {
      ctx.save();
      ctx.globalAlpha = gateActive;
      ctx.fillStyle = "#c93b2b";
      ctx.fillRect(gateX - 18, cy - 82, 8, 164);
      ctx.fillRect(gateX + 10, cy - 82, 8, 164);
      ctx.fillRect(gateX - 38, cy - 72, 76, 8);
      ctx.fillRect(gateX - 30, cy - 48, 60, 6);
      ctx.fillRect(gateX - 44, cy - 84, 88, 7);
      ctx.restore();
    }

    if (proofActive > 0.1) {
      const sx = w * 0.9;
      ctx.save();
      ctx.globalAlpha = proofActive;
      ctx.translate(sx, cy);
      ctx.rotate(-0.04);
      ctx.fillStyle = "#c93b2b";
      ctx.fillRect(-26, -26, 52, 52);
      ctx.strokeStyle = "rgba(255,247,235,0.68)";
      ctx.lineWidth = 1.5;
      ctx.strokeRect(-22, -22, 44, 44);
      ctx.fillStyle = "#fff7eb";
      ctx.font = "700 24px Georgia, serif";
      ctx.textAlign = "center";
      ctx.textBaseline = "middle";
      ctx.fillText("済", 0, 1);
      ctx.restore();
    }
  }

  let raf = null;
  let visible = true;
  const t0 = performance.now();

  if ("IntersectionObserver" in window) {
    const io = new IntersectionObserver((entries) => {
      visible = entries[0]?.isIntersecting ?? true;
    }, { rootMargin: "200px" });
    io.observe(canvas);
  }

  function frame(now) {
    if (visible) {
      smooth += (progress - smooth) * 0.1;
      drawScene((now - t0) / 1000, smooth);
    }
    if (!reduced) raf = requestAnimationFrame(frame);
  }
  if (reduced) drawScene(0, 0.85);
  else raf = requestAnimationFrame(frame);
  window.addEventListener("beforeunload", () => cancelAnimationFrame(raf));
})();
