#!/bin/sh
# Installs agent-bridge into a folder, and touches nothing else:
#
#   install.sh [folder]
#
# It downloads the binary for this computer and only keeps it if it is exactly the one below.
set -eu

# pinned by scripts/build.sh
version=0.3.0
darwin_arm64=b47e82faff04bc354622a7b3768c60cc9566b817d0db33e0164a190993c90c5d
darwin_amd64=807af1cc1d994baf178ac2e0a7e24fbec4d22ed1c1c032e8c16d454882e1df2c
linux_arm64=5ed40232e3cd66a7febfe5fd115d2a0bd7e07e41685249a483182449147db7c6
linux_amd64=57bcdfcd06b77986652c61e95db73e61b984ec8b9b5679f6c93de3029f2af146
windows_arm64=fb2ce324171983a74d3dfde4499e8f7205fd7e46ff99047da8c7427190d849b7
windows_amd64=1b384a8711791242a5e3b26e4f904ce107721a06f82237f7b81fcf79862a2bb7
# end

folder="${1:-.}"
fail() { printf 'agent-bridge: %s\n' "$1" >&2; exit 1; }

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  MINGW* | MSYS* | CYGWIN*) os=windows ;;
  *) fail "there is no binary for $(uname -s)" ;;
esac
case "$(uname -m)" in
  arm64 | aarch64) arch=arm64 ;;
  x86_64 | amd64) arch=amd64 ;;
  *) fail "there is no binary for $(uname -m)" ;;
esac
eval "expected=\$${os}_${arch}"
suffix=''
[ "$os" = windows ] && suffix='.exe'

# It never sees the name of the file: with a backslash in it, sha256sum changes what it writes.
checksum() { if command -v sha256sum >/dev/null; then sha256sum; else shasum -a 256; fi < "$1" | cut -d ' ' -f 1; }
program="$folder/agent-bridge$suffix"
if [ -f "$program" ] && [ "$(checksum "$program")" = "$expected" ]; then
  printf 'agent-bridge %s was already in %s\n' "$version" "$folder"
  exit 0
fi

mkdir -p "$folder"
download="$folder/.agent-bridge.download"
trap 'rm -f "$download"' EXIT
curl -fsSL --proto '=https' -o "$download" "https://github.com/lamasdev/agent-bridge-mcp/releases/download/v$version/agent-bridge-$os-$arch$suffix" || fail 'the download failed'

[ "$(checksum "$download")" = "$expected" ] || fail 'the download is not the expected binary, so it was not installed'

chmod +x "$download"
mv -f "$download" "$program"
printf 'agent-bridge %s is ready in %s\n' "$version" "$folder"
