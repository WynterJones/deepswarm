(() => {
  const INSTALLS = {
    npm: {
      cmd: "npm install -g deepswarm && deepswarm skill --install",
      note: "Installs the native binary for your OS and adds the skill to Claude Code, Codex and Antigravity."
    },
    shell: {
      cmd: "curl -fsSL https://deepswarm.wynter.ai/install.sh | sh",
      note: "For macOS and Linux. Verifies the download, then installs into ~/.local/bin."
    },
    go: {
      cmd: "go install github.com/WynterJones/deepswarm/cmd/deepswarm@latest",
      note: "Builds from the public GitHub module with Go 1.24 or newer."
    },
    source: {
      cmd: "git clone https://github.com/WynterJones/deepswarm.git && cd deepswarm && just install",
      note: "Builds deepswarm, plus the plan checker if you have Bloodlang installed."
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

  // Tabs: click, arrow keys, Home and End. Selection follows focus.
  function wireTabs(selector, onSelect) {
    const tabs = [...document.querySelectorAll(selector)];
    function select(tab, focus = false) {
      if (!tab) return;
      for (const t of tabs) {
        const on = t === tab;
        t.classList.toggle("is-active", on);
        t.setAttribute("aria-selected", String(on));
        t.tabIndex = on ? 0 : -1;
      }
      if (focus) tab.focus();
      onSelect(tab);
    }
    tabs.forEach((tab, i) => {
      tab.addEventListener("click", () => select(tab));
      tab.addEventListener("keydown", (e) => {
        const next = {
          ArrowRight: tabs[(i + 1) % tabs.length],
          ArrowDown: tabs[(i + 1) % tabs.length],
          ArrowLeft: tabs[(i - 1 + tabs.length) % tabs.length],
          ArrowUp: tabs[(i - 1 + tabs.length) % tabs.length],
          Home: tabs[0],
          End: tabs[tabs.length - 1],
        }[e.key];
        if (!next) return;
        e.preventDefault();
        select(next, true);
      });
    });
    return { select, tabs };
  }

  // Crossfade a command in place without moving the controls beside it
  function swapCommand(codeEl, copyEl, cmd) {
    copyEl?.setAttribute("data-copy", cmd);
    if (!codeEl) return;
    clearTimeout(codeEl._swap);
    if (reduced) {
      codeEl.textContent = cmd;
      return;
    }
    codeEl.classList.add("is-swapping");
    codeEl._swap = setTimeout(() => {
      codeEl.textContent = cmd;
      codeEl.scrollLeft = 0;
      codeEl.classList.remove("is-swapping");
    }, 85);
  }

  const modePanel = document.getElementById("mode-panel");
  const modeTabs = wireTabs(".mode-tab", (tab) => {
    modePanel?.setAttribute("aria-labelledby", tab.id);
    swapCommand(
      document.getElementById("m-cmd"),
      document.getElementById("m-copy"),
      `deepswarm plan --mode ${tab.dataset.mode} --out job.json && deepswarm run --spec job.json`
    );
  });

  wireTabs(".install-tab", (tab) => {
    const item = INSTALLS[tab.dataset.install] || INSTALLS.npm;
    swapCommand(document.getElementById("i-cmd"), document.getElementById("i-copy"), item.cmd);
    const note = document.getElementById("i-note");
    if (note) note.textContent = item.note;
  });

  // Hero simulator: phones get a top-to-bottom scene so labels and seals stay readable.
  // This runs before cels-player.js upgrades the element, so only one scene is ever fetched.
  const STAGES = {
    wide: { src: "/cels/deepswarm-hero.cels.json", poster: "/assets/deepswarm-hero-poster.webp" },
    portrait: { src: "/cels/deepswarm-hero-portrait.cels.json", poster: "/assets/deepswarm-hero-poster-portrait.webp" },
  };
  const narrow = matchMedia("(max-width: 640px)");
  function mountStage(swap) {
    const player = document.getElementById("hero-player");
    if (!player) return;
    const stage = narrow.matches ? STAGES.portrait : STAGES.wide;
    const target = swap ? player.cloneNode(true) : player;
    if (swap || narrow.matches) {
      target.setAttribute("src", stage.src);
      target.setAttribute("poster", stage.poster);
    }
    if (swap) player.replaceWith(target);
  }
  mountStage(false);
  narrow.addEventListener("change", () => mountStage(true));

  // Picking a speed in the simulator preselects the matching tier further down
  document.addEventListener("cels-select", (e) => {
    if (e.detail?.event !== "mode") return;
    modeTabs.select(modeTabs.tabs.find((t) => t.dataset.mode === e.detail.value));
  });

  // RabbitUI: light follows the pointer, presses compress. Each surface mounts as it nears the viewport.
  // If WebAssembly or the module is unavailable, the plain CSS states stay in charge.
  let rabbitHost = null;
  async function mountRabbit(surfaceEl) {
    try {
      rabbitHost ??= import("/rabbit/rabbit-host.js");
      const { mountRabbitSurface } = await rabbitHost;
      await mountRabbitSurface(surfaceEl, {
        navigation: false,
        wasmUrl: "/rabbit/rabbit-runtime.wasm",
        theme: "obsidian",
        enableGpu: true,
      });
    } catch (err) {
      console.warn("RabbitUI unavailable, using CSS states", err);
    }
  }
  const surfaces = document.querySelectorAll("[data-rabbit-surface]");
  if ("IntersectionObserver" in window && "WebAssembly" in window) {
    const io = new IntersectionObserver((entries) => {
      for (const entry of entries) {
        if (!entry.isIntersecting) continue;
        io.unobserve(entry.target);
        mountRabbit(entry.target);
      }
    }, { rootMargin: "240px" });
    const observe = () => surfaces.forEach((el) => io.observe(el));
    if (document.readyState === "complete") observe();
    else window.addEventListener("load", observe, { once: true });
  }
})();
