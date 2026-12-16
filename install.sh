#!/bin/sh
# Installs herdr-bridge from a GitHub release, verifies its checksum, and (on macOS) starts it at login.
#   curl -fsSL https://raw.githubusercontent.com/NelsonAlmeida-18/herdr-shepherd/main/install.sh | sh
#   ... | sh -s -- --keep-awake        extra flags go to `herdr-bridge install`
# Env: VERSION=v0.2.0 (default: latest release), PREFIX=$HOME/.local/bin
set -eu

REPO=NelsonAlmeida-18/herdr-shepherd
PREFIX=${PREFIX:-$HOME/.local/bin}

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case $(uname -m) in
  arm64 | aarch64) arch=arm64 ;;
  x86_64 | amd64) arch=amd64 ;;
  *) echo "unsupported CPU: $(uname -m)" >&2; exit 1 ;;
esac
case $os in darwin | linux) ;; *) echo "unsupported OS: $os" >&2; exit 1 ;; esac

# The redirect avoids the rate-limited REST API.
VERSION=${VERSION:-$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest" | sed 's|.*/tag/||')}
[ -n "$VERSION" ] || { echo "could not find a release; set VERSION=vX.Y.Z" >&2; exit 1; }

name=herdr-bridge_${VERSION}_${os}_${arch}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
base=https://github.com/$REPO/releases/download/$VERSION

echo "Downloading herdr-bridge $VERSION ($os/$arch)"
curl -fsSL -o "$tmp/$name.tar.gz" "$base/$name.tar.gz"
curl -fsSL -o "$tmp/SHA256SUMS.txt" "$base/SHA256SUMS.txt"

want=$(grep " $name.tar.gz\$" "$tmp/SHA256SUMS.txt" | cut -d' ' -f1)
have=$(if command -v sha256sum >/dev/null; then sha256sum "$tmp/$name.tar.gz"; else shasum -a 256 "$tmp/$name.tar.gz"; fi | cut -d' ' -f1)
[ -n "$want" ] && [ "$want" = "$have" ] || { echo "checksum mismatch, aborting" >&2; exit 1; }

tar -xzf "$tmp/$name.tar.gz" -C "$tmp"
mkdir -p "$PREFIX"
install -m 755 "$tmp/$name/herdr-bridge" "$PREFIX/herdr-bridge"
echo "Installed $PREFIX/herdr-bridge ($("$PREFIX/herdr-bridge" version))"

if [ "$os" = darwin ]; then
  "$PREFIX/herdr-bridge" install "$@"
else
  echo "No autostart on Linux yet: run '$PREFIX/herdr-bridge' under systemd or a terminal."
fi

cat <<EOF

Next:
  1. tailscale serve --bg 7777      # tailnet-only HTTPS, nothing is exposed to the internet
  2. $PREFIX/herdr-bridge pair      # shows a QR code; scan it in the app
EOF
case ":$PATH:" in *":$PREFIX:"*) ;; *) echo "(add $PREFIX to your PATH to run herdr-bridge directly)" ;; esac
