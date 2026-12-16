#!/bin/sh
# Installs the latest agentattic release into ~/.local/bin (override with BIN_DIR).
# Downloads only from github.com/celaldrg/agentattic and verifies the SHA-256 checksum.
set -eu

REPO="celaldrg/agentattic"
BIN_DIR="${BIN_DIR:-$HOME/.local/bin}"

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$os" in linux|darwin) ;; *) echo "unsupported OS: $os (use the Windows zip from the releases page)" >&2; exit 1 ;; esac
arch=$(uname -m)
case "$arch" in x86_64|amd64) arch=amd64 ;; arm64|aarch64) arch=arm64 ;; *) echo "unsupported CPU: $arch" >&2; exit 1 ;; esac

need() { command -v "$1" >/dev/null 2>&1 || { echo "missing required tool: $1" >&2; exit 1; }; }
need curl; need tar
if command -v sha256sum >/dev/null 2>&1; then sha="sha256sum"; else need shasum; sha="shasum -a 256"; fi

tag=$(curl -fsSL "https://api.github.com/repos/$REPO/releases/latest" | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n1)
[ -n "$tag" ] || { echo "could not determine the latest release" >&2; exit 1; }
ver=${tag#v}
file="agentattic_${ver}_${os}_${arch}.tar.gz"
base="https://github.com/$REPO/releases/download/$tag"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
echo "downloading agentattic $tag for $os/$arch"
curl -fsSL -o "$tmp/$file" "$base/$file"
curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt"
(cd "$tmp" && grep " $file\$" checksums.txt | $sha -c -) >/dev/null || { echo "checksum mismatch" >&2; exit 1; }
tar -xzf "$tmp/$file" -C "$tmp" agentattic
mkdir -p "$BIN_DIR"
install -m 0755 "$tmp/agentattic" "$BIN_DIR/agentattic"
echo "installed $BIN_DIR/agentattic"
case ":$PATH:" in *":$BIN_DIR:"*) ;; *) echo "note: add $BIN_DIR to your PATH" ;; esac
echo "next: agentattic serve --open"
