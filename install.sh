#!/bin/sh
# Installs agentattic into ~/.local/bin (override with BIN_DIR).
# Downloads only from github.com/celaldrg/agentattic and verifies the SHA-256 checksum.
#
# Optional environment:
#   BIN_DIR                 where to install (default ~/.local/bin)
#   AGENTATTIC_VERSION      a release tag such as v0.2.0 (default: latest release)
#   AGENTATTIC_DOWNLOAD_URL base URL holding the archives and checksums.txt
#                           (for mirrors and for testing a local snapshot build)
set -eu

REPO="celaldrg/agentattic"
BIN_DIR="${BIN_DIR:-$HOME/.local/bin}"

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$os" in
  linux|darwin) ;;
  mingw*|msys*|cygwin*) echo "on Windows, download the zip from https://github.com/$REPO/releases or run: go install github.com/$REPO/cmd/agentattic@latest" >&2; exit 1 ;;
  *) echo "unsupported OS: $os" >&2; exit 1 ;;
esac
arch=$(uname -m)
case "$arch" in x86_64|amd64) arch=amd64 ;; arm64|aarch64) arch=arm64 ;; *) echo "unsupported CPU: $arch" >&2; exit 1 ;; esac

need() { command -v "$1" >/dev/null 2>&1 || { echo "missing required tool: $1" >&2; exit 1; }; }
need curl; need tar
if command -v sha256sum >/dev/null 2>&1; then sha="sha256sum"; else need shasum; sha="shasum -a 256"; fi

tag="${AGENTATTIC_VERSION:-}"
if [ -z "$tag" ]; then
  tag=$(curl -fsSL "https://api.github.com/repos/$REPO/releases/latest" | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n1)
  [ -n "$tag" ] || { echo "could not determine the latest release (set AGENTATTIC_VERSION)" >&2; exit 1; }
fi
ver=${tag#v}
file="agentattic_${ver}_${os}_${arch}.tar.gz"
base="${AGENTATTIC_DOWNLOAD_URL:-https://github.com/$REPO/releases/download/$tag}"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM
echo "downloading agentattic $tag for $os/$arch"
curl -fsSL -o "$tmp/$file" "$base/$file" || { echo "download failed: $base/$file" >&2; exit 1; }
curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt" || { echo "download failed: $base/checksums.txt" >&2; exit 1; }
line=$(grep "  $file\$" "$tmp/checksums.txt" || true)
[ -n "$line" ] || { echo "no checksum listed for $file" >&2; exit 1; }
(cd "$tmp" && printf '%s\n' "$line" | $sha -c -) >/dev/null 2>&1 || { echo "checksum mismatch for $file" >&2; exit 1; }
tar -xzf "$tmp/$file" -C "$tmp" agentattic
mkdir -p "$BIN_DIR"
cp "$tmp/agentattic" "$BIN_DIR/agentattic.tmp"
chmod 0755 "$BIN_DIR/agentattic.tmp"
mv -f "$BIN_DIR/agentattic.tmp" "$BIN_DIR/agentattic"
echo "installed $BIN_DIR/agentattic ($("$BIN_DIR/agentattic" version 2>/dev/null || echo "$tag"))"
case ":$PATH:" in *":$BIN_DIR:"*) ;; *) echo "note: add $BIN_DIR to your PATH" ;; esac
echo "next: agentattic serve --open"
