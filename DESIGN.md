# DESIGN — DeepSwarm (`deepswarm.wynter.ai`)

## Job and visual direction
Developers using Claude Code (`claude`), Codex (`codex`), or Antigravity (`agy`) land on `deepswarm.wynter.ai` to grasp the **Plan High, Execute Cheap** supervisor architecture in under 5 seconds, copy the one-line install command, and pick one of the four swarm speeds (`Normal`, `Turbo`, `Insane`, `Army`).

Visual world: **Nocturnal Sumi-e Architect's Studio** — tactile dark washi paper grain (`#0c0d0f`), layered lacquer cards (`#131518`) with fine architectural shoji hairlines and corner registration ticks, warm ivory ink (`#f3ede1`), brushed brass numerals (`#d4ad68`), and carved vermilion hanko seals (`#c93b2b`). Anchored by the overhanging slanted (`-3deg`) samurai-hornet `DEEPSWARM` sticker logo in the sticky header and matching app icon in the install card.

## Design system tokens & typography
- **Fonts:**
  - Display headlines: `Bricolage Grotesque` (700/800, tight `-0.03em` tracking, optical kinetic weight) paired with `Instrument Serif` italic contrast accents for editorial cadence.
  - Body & UI copy: `Plus Jakarta Sans` (400/500/600, relaxed `1.58` line-height, `>= 7:1` primary contrast and `>= 4.6:1` secondary `#b5aea0` contrast on `#0c0d0f`).
  - CLI commands, byte sizes & tabular metrics: `JetBrains Mono` (`font-variant-numeric: tabular-nums`).
- **Tactile controls:**
  - Primary CTA (`.btn-seal`): single-hue vermilion vertical tonal gradient (`#d64534` → `#b63121`), `inset 0 1px 0 rgba(255,255,255,0.28)`, `inset 0 -2px 0 rgba(10,10,13,0.35)`, hover `-1px` lift, `:active scale(0.97)` press feedback (`150ms cubic-bezier(0.23, 1, 0.32, 1)`).
  - Active tabs (`.mode-tab.is-active`, `.install-tab.is-active`): solid `#f3ede1` ivory fill with `#0c0d0f` ink (never bottom border bars).
  - Centered toast notice (`.toast`): `#111114` surface, `#ffffff` text, explicit dismiss button (`aria-label="Dismiss notice"`), Esc handler, pause-on-hover 4.5s auto-dismiss.
- **Typographic & scroll motion:**
  - Compositor-safe masked line ink-rise (`clip-path: inset(0 0 100% 0)` → `inset(0 0 0 0)` + `translateY`) with `@supports (animation-delay: calc(sibling-index() * 0.07s))` stagger and `:nth-child` fallback.
  - Scroll-driven kinetic chapter numerals (`@supports ((animation-timeline: view()) and (animation-range: entry))` gated behind `@media (prefers-reduced-motion: no-preference)`), 60fps sticky sumi-ink Enso → parallel lanes → Torii gate canvas, and smooth tabular counter interpolation on mode switches.

## States and layout
- **Desktop (`1440px`):** 68px sticky header (`overflow: visible`) with overhanging `-3deg` `DEEPSWARM` sticker logo (tucks cleanly on scroll via `.head.is-scrolled`), asymmetric hero with instant install command box, two-column sticky scroll narrative (`stage-pin` + 5 scroll beats), interactive 4-mode console with 64-worker grid, dedicated Download & Install section (curl script, Go install, direct platform binaries, public GitHub repo), 3-CLI cards, compact `<details>` FAQ, `<wynter-ecosystem theme="dark">`, and single quiet `"Created by Wynter Jones"` footer.
- **Tablet & Mobile (`768px`, `375px`):** Zero horizontal overflow (`overflow-x: clip` + `minmax(0, 1fr)` tracks); overhanging logo scales smoothly via `clamp(176px, 23vw, 292px)`; mobile header keeps logo + tactile `Install` CTA without wrapping onto two lines; content-width CTAs; 64-dot grid reflows to 8 columns.
- **Reduced motion (`prefers-reduced-motion: reduce`):** Disables scroll-driven movement, continuous scroll indicator, and canvas RAF loop (renders settled Act 05 proof frame immediately).

## Acceptance
Critical route: `/` (`https://deepswarm.wynter.ai/`). Primary actions: copy install command (`curl -fsSL https://deepswarm.wynter.ai/install.sh | sh`), switch install/mode tabs, inspect platform downloads and GitHub repo.

```bloodline
target logo .brand-logo img
expect logo.count == 1

target mode_tabs .mode-tab
expect mode_tabs.count == 4

target install_box #install
expect install_box.count == 1

target cli_cards .cli-card
expect cli_cards.count == 3

target ecosystem wynter-ecosystem
expect ecosystem.count == 1

target footer footer.foot
expect footer.count == 1
```
