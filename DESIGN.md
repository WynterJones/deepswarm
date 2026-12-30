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
  - Primary CTA (`.btn-seal`): single-hue vermilion vertical tonal gradient (`#d64534` → `#b63121`), `inset 0 1px 0 rgba(255,255,255,0.28)`, `inset 0 -2px 0 rgba(10,10,13,0.35)`, light-only hover (no lift), and a soft RabbitUI press. `:active scale(0.97)` stays as the CSS fallback.
  - Active tabs (`.mode-tab.is-active` speed cards, `.install-tab.is-active`, and the simulator's speed seals): solid `#f3ede1` ivory fill with `#0c0d0f` ink (never bottom border bars).
  - RabbitUI surfaces (`[data-rabbit-surface]`, `site-src/rabbit/`): speed cards, architecture cards, CLI cards, download chips, install tabs and CTAs. Hover moves light only (`0px` wobble), a press compresses through `matrix3d`, and release returns to `transform: none`. The kernel owns `transform` on `[data-rabbit-ready]`, so CSS never transitions it there. Radii stay at `11px`/`12px` to match the GPU rim.
  - Centered toast notice (`.toast`): `#111114` surface, `#ffffff` text, explicit dismiss button (`aria-label="Dismiss notice"`), Esc handler, pause-on-hover 4.5s auto-dismiss.
- **Motion:**
  - Hero headline ink-rise (`opacity` + `translateY`, `420ms`) with a `sibling-index()` stagger and `:nth-child` fallback.
  - The signature motion is the Cels hero simulator (`site-src/cels/cels-apps.js`): Planner → plan check → parallel Flash lanes → torii merge gate. Lane count, readouts, seals and stamps run on Blood WASM spring channels. It tours the speeds, rests on a merged Army wave, and draws no frames at rest.

## Hero simulator contract
- **Two scenes, one app:** `deepswarm-hero.cels.json` (`640x400`, left to right) and `deepswarm-hero-portrait.cels.json` (`400x632`, top to bottom, `<= 640px`). `app.js` picks one before the player upgrades.
- **Honest numbers:** packets match the real worker counts in `internal/runner/spec.go` (`4/12/32/64`). Lanes (`3/6/10/16`) are a drawing aid. Cost is `$0.50 / 221` per file. Speedup is labelled `Max` because it assumes same-size files.
- **Conflict text** mirrors the real `deepswarm-plan-check` overlap error.
- **Posters** (`assets/deepswarm-hero-poster*.webp`) are the app's own first frame. Recapture them after any visual change to the simulator.
- **Vendored runtimes:** `site-src/cels/{cels-player.js,cels-runtime.wasm}` and `site-src/rabbit/*` are unmodified upstream copies. The build stamps a content hash on every reference.

## States and layout
- **Desktop (`1440px`):** 68px sticky header (`overflow: visible`) with overhanging `-3deg` `DEEPSWARM` sticker logo (tucks cleanly on scroll via `.head.is-scrolled`), two-column hero (promise, install command, CTAs beside the simulator), cost argument (two real bills beside a comparison table), four architecture cards, four speed cards with worker pips and one command, 3 CLI cards, Install section (npm, shell, Go, source, direct downloads), compact `<details>` FAQ, `<wynter-ecosystem theme="dark">`, and single quiet `"Created by Wynter Jones"` footer. Everything shares one `1240px` wrap.
- **Tablet (`<= 1080px`):** hero stacks, card grids go to 2 columns.
- **Mobile (`375px`):** zero horizontal overflow (`overflow-x: clip` + `minmax(0, 1fr)` tracks), portrait simulator, logo scales via `clamp()`, header keeps logo + `Get DeepSwarm`, content-width CTAs.
- **Reduced motion (`prefers-reduced-motion: reduce`):** the simulator holds one still frame. Speeds and conflict still work and jump straight to the result. Play switches between the running and merged frames.
- **No JavaScript or WebAssembly:** the hero shows its poster image and cards keep plain CSS states.

## Acceptance
Critical route: `/` (`https://deepswarm.wynter.ai/`). Primary actions: copy install command (`npm install -g deepswarm && deepswarm skill --install`), use the hero simulator, switch install/mode tabs, inspect platform downloads and GitHub repo.

```bloodline
target logo .brand-logo img
expect logo.count == 1

target mode_tabs .mode-tab
expect mode_tabs.count == 4

target install_box #install
expect install_box.count == 1

target hero_stage #hero-player
expect hero_stage.count == 1

target arch_cards .arch-card
expect arch_cards.count == 4

target cli_cards .cli-card
expect cli_cards.count == 3

target ecosystem wynter-ecosystem
expect ecosystem.count == 1

break buttons.lines on .tier because each speed card is itself the tab, so it holds a name, count, use and limits

target footer footer.foot
expect footer.count == 1
```
