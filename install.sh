#!/bin/sh
# Installs agent-bridge into a folder, and touches nothing else:
#
#   install.sh [folder]
#
# It downloads the binary for this computer and only keeps it if it is exactly the one below.
set -eu

# pinned by scripts/build.sh
version=0.3.1
darwin_arm64=a7214c468fb7708ff5188761b6b7e014c65d60360b2eb75c081b534a9486402f
darwin_amd64=aa4ef9467a99914ca26a732c6b976ceaebad1ca32eb06b01a87b0667bb2dcbcb
linux_arm64=e91c5e38a8a2fa7936326da7345a7ce5fd4f7a676915df5135976cdeaf88216f
linux_amd64=32df19149568b979fdde108c48578fc2a9995955b43cfa4ca0e8f474eaf0bca7
windows_arm64=3bbc2a98f8e88d7541c6d31e39e5ff82046d8dae35b11d7118ecfd748989300b
windows_amd64=a81cdbbc5d7df115d60404e3c26086543372e99c1425e5b9999ab9e6c7c84ba7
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
