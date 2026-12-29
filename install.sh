#!/bin/sh
# Installs agent-bridge into a folder, and touches nothing else:
#
#   install.sh [folder]
#
# It downloads the binary for this computer and only keeps it if it is exactly the one below.
set -eu

# pinned by scripts/build.sh
version=0.2.0
darwin_arm64=b10f548976e5072d50a1fddb5b46f9164a5089f99ccb85accd07ae4a55a91e9a
darwin_amd64=57731b9981fe3c42e91d9923df772b0bf17382a2090bbf69b0960c3c786e2e40
linux_arm64=aaebc9b7f0e381930770333766b24f98b7388c82fee94973cc345d3932980c0b
linux_amd64=a08917cfbcd0e630503051c741fb254257811af31470380dc8bf463ad0c1b9f8
windows_arm64=6687249d717fed4b3db8fc2bbf8129a4bef52f702a14f99f0bcd6dc75f2591d3
windows_amd64=80f6a9211af8af48691747aaa1a8b9253c41308ecec66dfb46b2231cef778b90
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

mkdir -p "$folder"
download="$folder/.agent-bridge.download"
trap 'rm -f "$download"' EXIT
curl -fsSL --proto '=https' -o "$download" "https://github.com/lamasdev/agent-bridge-mcp/releases/download/v$version/agent-bridge-$os-$arch$suffix" || fail 'the download failed'

if command -v sha256sum >/dev/null; then actual="$(sha256sum "$download")"; else actual="$(shasum -a 256 "$download")"; fi
[ "${actual%% *}" = "$expected" ] || fail 'the download is not the expected binary, so it was not installed'

chmod +x "$download"
mv -f "$download" "$folder/agent-bridge$suffix"
printf 'agent-bridge %s is ready in %s\n' "$version" "$folder"
