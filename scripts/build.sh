#!/usr/bin/env bash
# Builds every binary into dist/. The same source always gives the same files, on any computer:
# that is how install.sh can know what each binary has to be before it is published.
#
#   scripts/build.sh          builds, and fails if install.sh expects anything else
#   scripts/build.sh --pin    builds, and writes the new version and checksums into install.sh
set -euo pipefail
cd "$(dirname "$0")/.."

targets='darwin-arm64 darwin-amd64 linux-arm64 linux-amd64 windows-arm64 windows-amd64'
version="$(sed -n 's/^const version = "\(.*\)"$/\1/p' main.go)"
sha256() { if command -v sha256sum >/dev/null; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d ' ' -f 1; }

# Nothing from this computer may end up in the binaries.
export CGO_ENABLED=0 GOTOOLCHAIN="$(sed -n 's/^go /go/p' go.mod)" GOFLAGS= GOEXPERIMENT= GOAMD64=v1 GOARM64=v8.0
rm -rf dist && mkdir dist
checksums="version=$version"$'\n'
for target in $targets; do
  file="dist/agent-bridge-$target"
  [ "${target%-*}" = windows ] && file="$file.exe"
  GOOS="${target%-*}" GOARCH="${target#*-}" go build -trimpath -buildvcs=false -ldflags '-s -w -buildid=' -o "$file" .
  checksums+="${target//-/_}=$(sha256 "$file")"$'\n'
done

pinned="$(sed -n '/^# pinned/,/^# end/p' install.sh | sed '1d;$d')"
if [ "${1:-}" = --pin ]; then
  { sed '/^# pinned/q' install.sh; printf '%s' "$checksums"; sed -n '/^# end/,$p' install.sh; } > dist/install.sh
  cat dist/install.sh > install.sh && rm dist/install.sh
  echo "install.sh now installs $version"
elif [ "$pinned"$'\n' != "$checksums" ]; then
  echo 'These are not the binaries that install.sh expects. Run scripts/build.sh --pin' >&2
  diff <(printf '%s\n' "$pinned") <(printf '%s' "$checksums") >&2 || true
  exit 1
else
  echo "$version matches install.sh"
fi
