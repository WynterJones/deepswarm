#!/usr/bin/env node
import fs from 'node:fs';
import path from 'node:path';
import crypto from 'node:crypto';

const ROOT = path.resolve(path.dirname(new URL(import.meta.url).pathname), '..');
const SRC = path.join(ROOT, 'site-src');
const OUT = path.join(ROOT, 'site');

fs.rmSync(OUT, { recursive: true, force: true });
fs.mkdirSync(path.join(OUT, 'assets'), { recursive: true });

// Content-hash CSS and JS so Cloudflare zone caching never serves stale bundles.
function writeHashed(name, ext) {
  const raw = fs.readFileSync(path.join(SRC, name));
  const hash = crypto.createHash('sha256').update(raw).digest('hex').slice(0, 10);
  const outName = `${path.basename(name, ext)}-${hash}${ext}`;
  fs.writeFileSync(path.join(OUT, 'assets', outName), raw);
  return `/assets/${outName}`;
}

const cssPath = writeHashed('styles.css', '.css');
const jsPath = writeHashed('app.js', '.js');

let html = fs.readFileSync(path.join(SRC, 'index.html'), 'utf8');
html = html.replace('__CSS__', cssPath).replace('__JS__', jsPath);
fs.writeFileSync(path.join(OUT, 'index.html'), html);
fs.copyFileSync(path.join(SRC, 'install.sh'), path.join(OUT, 'install.sh'));

for (const f of fs.readdirSync(path.join(SRC, 'assets'))) {
  fs.copyFileSync(path.join(SRC, 'assets', f), path.join(OUT, 'assets', f));
}

fs.writeFileSync(path.join(OUT, 'robots.txt'),
  `User-agent: *\nContent-Signal: search=yes, ai-input=yes, ai-train=no\nAllow: /\n\nSitemap: https://deepswarm.wynter.ai/sitemap.xml\n`);

fs.writeFileSync(path.join(OUT, 'sitemap.xml'),
  `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n  <url><loc>https://deepswarm.wynter.ai/</loc></url>\n</urlset>\n`);

fs.writeFileSync(path.join(OUT, 'llms.txt'), `# DeepSwarm (deepswarm.wynter.ai)

> Plan high. Execute cheap. Zero-dependency Go 1.25 supervisor CLI + local Bloodlang plan validator for running parallel DeepSeek V4.1 Flash worker waves over OpenRouter. Works identically in Antigravity (agy), Claude Code (claude), and Codex (codex).

## Install
- npm (macOS, Linux & Windows native binary): npm install -g deepswarm && deepswarm skill --install
- Shell (macOS & Linux): curl -fsSL https://deepswarm.wynter.ai/install.sh | sh
- Go 1.24+: go install github.com/WynterJones/deepswarm/cmd/deepswarm@latest
- Public GitHub repo: https://github.com/WynterJones/deepswarm

## Modes
- normal: 4 workers, $0.25 cap, reasoning low, 2 retries
- turbo: 12 workers, $0.75 cap, reasoning off, 2 retries
- insane: 32 workers, $1.50 cap, reasoning off, 2 retries
- army: 64 workers, $3.00 cap, reasoning off, 3 retries (requires gate_cmd + disjoint files on every task)

## Commands
- pbpaste | deepswarm set-key (saves & verifies key in ~/.config/deepswarm/env)
- deepswarm doctor
- deepswarm modes
- deepswarm plan [--from-bleeds] --mode normal|turbo|insane|army --out job.json
- deepswarm-plan-check job.json (Bloodlang local zero-network validator)
- deepswarm run [--spec job.json | --from-bleeds] [--resume] [--dry-run]
- deepswarm skill --install (auto-wires Claude Code, Codex, and Antigravity skill)
- deepswarm eval --spec job.json --modes normal,turbo --runs 2
- deepswarm ask --system "Return JSON only." --prompt "..."

## Measured Live Results (deepseek/deepseek-v4.1-flash-1214 on OpenRouter)
- 221 DESIGN.md design-system specifications + 388 Chrome preview renders: $0.50 total
- 96 strict-typed React/TSX UI blocks (41k LOC, 0 TypeScript or lint errors): $0.07 total
`);

const csp = [
  "default-src 'self'",
  "script-src 'self' https://stats.wynter.ai https://wynter.ai https://static.cloudflareinsights.com",
  "style-src 'self' 'unsafe-inline' https://fonts.googleapis.com https://wynter.ai",
  "font-src 'self' https://fonts.gstatic.com",
  "img-src 'self' data: https:",
  "connect-src 'self' https://stats.wynter.ai https://wynter.ai https://cloudflareinsights.com",
  "base-uri 'self'",
  "form-action 'self'",
  "frame-ancestors 'none'",
].join('; ');

fs.writeFileSync(path.join(OUT, '_headers'), `/*
  Content-Security-Policy: ${csp}
  X-Content-Type-Options: nosniff
  X-Frame-Options: DENY
  Referrer-Policy: strict-origin-when-cross-origin
  Strict-Transport-Security: max-age=31536000; includeSubDomains
/assets/*
  Cache-Control: public, max-age=31536000, immutable
/install.sh
  Content-Type: text/plain; charset=utf-8
  Cache-Control: public, max-age=300
/llms.txt
  Content-Type: text/plain; charset=utf-8
  Access-Control-Allow-Origin: *
`);

console.log(`built deepswarm.wynter.ai -> site/ (${cssPath}, ${jsPath})`);
