#!/bin/sh
# Install the latest prebuilt sephira binary from GitHub Releases.
# Usage: curl -fsSL https://raw.githubusercontent.com/Allan-Ngugi-Nganga/sephira/main/scripts/install.sh | sh
set -eu

REPO="Allan-Ngugi-Nganga/sephira"
INSTALL_DIR="${INSTALL_DIR:-$HOME/.local/bin}"

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$os" in
  darwin|linux) ;;
  mingw*|msys*|cygwin*|windows*)
    echo "Windows: download sephira-windows-amd64.exe from https://github.com/$REPO/releases/latest" >&2
    exit 1 ;;
  *) echo "sephira: unsupported OS '$os' (Linux and macOS are supported by this script)" >&2; exit 1 ;;
esac

arch=$(uname -m)
case "$arch" in
  x86_64|amd64) arch=amd64 ;;
  arm64|aarch64) arch=arm64 ;;
  *) echo "sephira: unsupported architecture '$arch'" >&2; exit 1 ;;
esac

asset="sephira-$os-$arch"
url="https://github.com/$REPO/releases/latest/download/$asset"

mkdir -p "$INSTALL_DIR"
tmp=$(mktemp "${TMPDIR:-/tmp}/sephira.XXXXXX")
trap 'rm -f "$tmp"' EXIT INT TERM

echo "Downloading $asset (latest release)..."
if command -v curl >/dev/null 2>&1; then
  curl -fsSL "$url" -o "$tmp"
elif command -v wget >/dev/null 2>&1; then
  wget -qO "$tmp" "$url"
else
  echo "sephira: need curl or wget" >&2; exit 1
fi
chmod +x "$tmp"
if [ "$os" = "darwin" ]; then
  xattr -d com.apple.quarantine "$tmp" 2>/dev/null || true
fi
mv "$tmp" "$INSTALL_DIR/sephira"
trap - EXIT

echo "Installed $INSTALL_DIR/sephira"
case ":$PATH:" in
  *":$INSTALL_DIR:"*) ;;
  *) echo "Add it to your PATH:  export PATH=\"$INSTALL_DIR:\$PATH\"" ;;
esac
echo "Next:  sephira doctor   then   sephira capture -source all -db ./sephira.db"
