# deepswarm — Maintained Justfile (https://just.systems)

set shell := ["bash", "-cu"]
set dotenv-load

# Show all available recipes
[default]
help:
    @just --list --unsorted

# Build static site into site/
site:
    node scripts/build-site.mjs

# Preview static site locally on :4321
dev: site
    python3 -m http.server 4321 --bind 0.0.0.0 --directory site

# Run Go vet + Bloodlang check & lint (when blood is installed)
lint:
    go vet ./...
    if command -v blood >/dev/null 2>&1; then (cd blood && blood check && blood lint); fi

# Run race-enabled Go test suite + Bloodlang plan-check tests
test:
    go test -race ./...
    if command -v blood >/dev/null 2>&1; then (cd blood && blood test); fi

# Build Go CLI and optional Bloodlang validator
build:
    go build ./cmd/deepswarm
    if command -v blood >/dev/null 2>&1; then (cd blood && blood build main -o ../dist/deepswarm-plan-check-darwin-arm64); fi

# Install deepswarm + deepswarm-plan-check into ~/.local/bin
install:
    mkdir -p "$HOME/.local/bin"
    go build -o "$HOME/.local/bin/deepswarm" ./cmd/deepswarm
    if command -v blood >/dev/null 2>&1; then (cd blood && blood build main -o "$HOME/.local/bin/deepswarm-plan-check"); fi
    "$HOME/.local/bin/deepswarm" version

# Cross-compile release tarballs + SHA256SUMS.txt into dist/
release version="0.2.0":
    bash scripts/build-release.sh "{{version}}"

# Run full quality & security verification gates
check:
    farmwork gates

# Run deterministic secrets & dependency security scan
security:
    farmwork security

# Refresh _AUDIT/FARMHOUSE.md and tend the Idea Garden
audit:
    farmwork audit

# Show project health score & status
status:
    farmwork status
