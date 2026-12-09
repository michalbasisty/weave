#!/bin/sh
# Install weave from its GitHub release, checksum-verified.
#
#   curl -fsSL https://raw.githubusercontent.com/michalbasisty/weave/main/install.sh | sh
#
# WEAVE_VERSION=0.11.0  installs that release instead of the latest.
# WEAVE_INSTALL_DIR=…   installs there instead of ~/.local/bin.
set -eu

repo="michalbasisty/weave"
base="${WEAVE_GITHUB_URL:-https://github.com}/$repo/releases"
dir="${WEAVE_INSTALL_DIR:-$HOME/.local/bin}"

say() { printf '%s\n' "$*" >&2; }
die() { say "weave install: $*"; exit 1; }

case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  MINGW* | MSYS* | CYGWIN*) die "on Windows, run in PowerShell: irm https://raw.githubusercontent.com/$repo/main/install.ps1 | iex" ;;
  *) die "no release binary for $(uname -s); install Go 1.25+ and run: go install github.com/$repo/cmd/weave@latest" ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) die "no release binary for $(uname -m); install Go 1.25+ and run: go install github.com/$repo/cmd/weave@latest" ;;
esac

if command -v curl >/dev/null 2>&1; then
  fetch() { curl -fsSL --retry 3 -o "$2" "$1"; }
elif command -v wget >/dev/null 2>&1; then
  fetch() { wget -q -O "$2" "$1"; }
else
  die "needs curl or wget"
fi

if command -v sha256sum >/dev/null 2>&1; then
  sum() { sha256sum "$1" | cut -d ' ' -f 1; }
elif command -v shasum >/dev/null 2>&1; then
  sum() { shasum -a 256 "$1" | cut -d ' ' -f 1; }
else
  die "needs sha256sum or shasum to verify the download"
fi

if [ -n "${WEAVE_VERSION:-}" ]; then
  url="$base/download/v${WEAVE_VERSION#v}"
else
  url="$base/latest/download"
fi

name="weave-$os-$arch"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT INT TERM

say "downloading $name from $url"
fetch "$url/$name" "$tmp/weave" || die "could not download $url/$name"
fetch "$url/checksums.txt" "$tmp/checksums.txt" || die "could not download $url/checksums.txt"

want="$(awk -v n="$name" '$2 == n || $2 == "*" n { print $1 }' "$tmp/checksums.txt")"
[ -n "$want" ] || die "checksums.txt has no entry for $name"
got="$(sum "$tmp/weave")"
[ "$want" = "$got" ] || die "checksum mismatch for $name (want $want, got $got); nothing installed"

chmod +x "$tmp/weave"
mkdir -p "$dir"
mv "$tmp/weave" "$dir/weave"
say "installed $("$dir/weave" version 2>/dev/null || echo weave) to $dir/weave"

case ":$PATH:" in
  *":$dir:"*) ;;
  *) say "add it to your PATH:  export PATH=\"$dir:\$PATH\"" ;;
esac
say "try it:  weave demo --live"
