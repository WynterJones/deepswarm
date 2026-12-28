#!/usr/bin/env bash
set -euo pipefail

VER="${1:-0.2.0}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DIST="$ROOT/dist"

rm -rf "$DIST"
mkdir -p "$DIST"

# Build optional Bloodlang macOS arm64 companion binary when blood toolchain is present.
BLOOD_BIN=""
if command -v blood >/dev/null 2>&1; then
  (cd "$ROOT/blood" && blood build main -o "$DIST/deepswarm-plan-check")
  BLOOD_BIN="$DIST/deepswarm-plan-check"
fi

TARGETS=(
  "darwin arm64"
  "darwin amd64"
  "linux amd64"
  "linux arm64"
)

for pair in "${TARGETS[@]}"; do
  read -r goos goarch <<<"$pair"
  stage="$DIST/stage-${goos}-${goarch}"
  mkdir -p "$stage"
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
    go build -trimpath -ldflags="-s -w" -o "$stage/deepswarm" "$ROOT/cmd/deepswarm"
  cp "$ROOT/README.md" "$ROOT/LICENSE" "$stage/"
  if [[ "$goos" == "darwin" && "$goarch" == "arm64" && -n "$BLOOD_BIN" && -f "$BLOOD_BIN" ]]; then
    cp "$BLOOD_BIN" "$stage/deepswarm-plan-check"
    chmod +x "$stage/deepswarm-plan-check"
  fi
  archive="deepswarm_${VER}_${goos}_${goarch}.tar.gz"
  tar -C "$stage" -czf "$DIST/$archive" .
  rm -rf "$stage"
  echo "packaged $archive"
done

rm -f "$BLOOD_BIN"
(
  cd "$DIST"
  shasum -a 256 deepswarm_*.tar.gz > SHA256SUMS.txt
)
cat "$DIST/SHA256SUMS.txt"
