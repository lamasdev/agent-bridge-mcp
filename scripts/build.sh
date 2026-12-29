#!/usr/bin/env bash
# Builds every binary into dist/. The same source always gives the same files, on any computer:
# that is how the installers can know what each binary has to be before it is published.
#
#   scripts/build.sh          builds, and fails if the installers expect anything else
#   scripts/build.sh --pin    builds, and writes the new version and checksums into both installers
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

# The same lines, as PowerShell writes them.
checksums_ps1="$(printf '%s' "$checksums" | grep -E '^(version|windows_)' | sed -E "s/^(.*)=(.*)$/\$\1 = '\2'/")"$'\n'

pinned() { sed -n '/^# pinned/,/^# end/p' "$1" | sed '1d;$d'; }
pin() {
  { sed '/^# pinned/q' "$1"; printf '%s' "$2"; sed -n '/^# end/,$p' "$1"; } > "dist/$1"
  cat "dist/$1" > "$1" && rm "dist/$1"
}
if [ "${1:-}" = --pin ]; then
  pin install.sh "$checksums"
  pin install.ps1 "$checksums_ps1"
  echo "The installers now install $version"
elif [ "$(pinned install.sh)"$'\n' = "$checksums" ] && [ "$(pinned install.ps1)"$'\n' = "$checksums_ps1" ]; then
  echo "$version matches the installers"
else
  echo 'These are not the binaries that the installers expect. Run scripts/build.sh --pin' >&2
  printf '%s' "$checksums" >&2
  exit 1
fi
