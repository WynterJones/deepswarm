#!/bin/sh
# DeepSwarm verified binary + agent skill installer for macOS & Linux.
# Usage: curl -fsSL https://deepswarm.wynter.ai/install.sh | sh
set -eu

REPO="WynterJones/deepswarm"
VERSION="${DEEPSWARM_VERSION:-0.2.0}"
BINDIR="${BINDIR:-$HOME/.local/bin}"

uname_s="$(uname -s)"
uname_m="$(uname -m)"

case "$uname_s" in
  Darwin) goos="darwin" ;;
  Linux)  goos="linux" ;;
  *)
    echo "Unsupported OS: $uname_s (try: go install github.com/$REPO/cmd/deepswarm@latest)" >&2
    exit 1
    ;;
esac

case "$uname_m" in
  arm64|aarch64) goarch="arm64" ;;
  x86_64|amd64)  goarch="amd64" ;;
  *)
    echo "Unsupported architecture: $uname_m (try: go install github.com/$REPO/cmd/deepswarm@latest)" >&2
    exit 1
    ;;
esac

archive="deepswarm_${VERSION}_${goos}_${goarch}.tar.gz"
base_url="${DEEPSWARM_RELEASE_BASE:-https://github.com/$REPO/releases/download/v$VERSION}"

tmpdir="$(mktemp -d)"
cleanup() { rm -rf "$tmpdir"; }
trap cleanup EXIT INT TERM

echo "Downloading DeepSwarm v${VERSION} (${goos}/${goarch})..."
curl -fsSL "$base_url/$archive" -o "$tmpdir/$archive"
curl -fsSL "$base_url/SHA256SUMS.txt" -o "$tmpdir/SHA256SUMS.txt"

(
  cd "$tmpdir"
  grep "  $archive\$" SHA256SUMS.txt > expected.sha256
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum -c expected.sha256 >/dev/null
  else
    shasum -a 256 -c expected.sha256 >/dev/null
  fi
)

mkdir -p "$tmpdir/unpack" "$BINDIR"
tar -xzf "$tmpdir/$archive" -C "$tmpdir/unpack"
install -m 0755 "$tmpdir/unpack/deepswarm" "$BINDIR/deepswarm"

if [ -f "$tmpdir/unpack/deepswarm-plan-check" ]; then
  install -m 0755 "$tmpdir/unpack/deepswarm-plan-check" "$BINDIR/deepswarm-plan-check"
  echo "Installed $BINDIR/deepswarm + $BINDIR/deepswarm-plan-check (Bloodlang validator)"
else
  echo "Installed $BINDIR/deepswarm"
fi

if [ "${DEEPSWARM_SKIP_SKILL:-0}" != "1" ]; then
  "$BINDIR/deepswarm" skill --install 2>/dev/null || true
fi

case ":$PATH:" in
  *":$BINDIR:"*) ;;
  *) echo "Add $BINDIR to your PATH:  export PATH=\"$BINDIR:\$PATH\"" ;;
esac

"$BINDIR/deepswarm" version
