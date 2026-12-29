#!/bin/sh
# Installs agent-bridge into a folder, and touches nothing else:
#
#   install.sh [folder]
#
# It downloads the binary for this computer and only keeps it if it is exactly the one below.
set -eu

# pinned by scripts/build.sh
version=0.4.0
darwin_arm64=7fbd4901fcc29748f5d3c5129507b28a523e559c34dd9af52a8f8986012b87cb
darwin_amd64=269d4fca846cc0872b57cde264f1416c558707362e99eb9d45cd7b90be42a45c
linux_arm64=9dd70c8b3999600caad9b53e61c5278d9b33bf79353e7f8da210d4a406ecbdc4
linux_amd64=96a417e6202585eed786264104b709ca0aeb32a799fd1ff3d7af0d9e643a2fe6
windows_arm64=b9272d02d02f7703abecb08a7ee7fd2cd36f4d471685c62a189dcd6c0d381d31
windows_amd64=1b3d2a08ee0119a6922b80d69ae85d9d80bcb0675e2b669c4d6b3e4cd76c65fa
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
