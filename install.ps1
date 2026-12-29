# Installs agent-bridge into a folder on Windows, and touches nothing else:
#
#   & ([scriptblock]::Create((irm <address of this file>))) [folder]
#
# It downloads the binary for this computer and only keeps it if it is exactly the one below.
param([string]$Folder = '.')
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

# pinned by scripts/build.sh
$version = '0.3.0'
$windows_arm64 = 'fb2ce324171983a74d3dfde4499e8f7205fd7e46ff99047da8c7427190d849b7'
$windows_amd64 = '1b384a8711791242a5e3b26e4f904ce107721a06f82237f7b81fcf79862a2bb7'
# end

# A 32-bit PowerShell says what the computer really is in the second variable.
$system = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
switch ($system) {
  'ARM64' { $arch = 'arm64'; $expected = $windows_arm64 }
  'AMD64' { $arch = 'amd64'; $expected = $windows_amd64 }
  default { throw "agent-bridge: there is no binary for $system" }
}

$null = New-Item -ItemType Directory -Force -Path $Folder
$Folder = (Resolve-Path -LiteralPath $Folder).ProviderPath
$program = Join-Path $Folder 'agent-bridge.exe'
if ((Test-Path -LiteralPath $program) -and (Get-FileHash -LiteralPath $program -Algorithm SHA256).Hash -eq $expected) {
  Write-Output "agent-bridge $version was already in $Folder"
  return
}

$download = Join-Path $Folder '.agent-bridge.download'
try {
  [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
  Invoke-WebRequest -UseBasicParsing -OutFile $download "https://github.com/lamasdev/agent-bridge-mcp/releases/download/v$version/agent-bridge-windows-$arch.exe"
  if ((Get-FileHash -LiteralPath $download -Algorithm SHA256).Hash -ne $expected) {
    throw 'agent-bridge: the download is not the expected binary, so it was not installed'
  }
  Move-Item -Force -LiteralPath $download -Destination $program
} finally {
  if (Test-Path -LiteralPath $download) { Remove-Item -Force -LiteralPath $download }
}
Write-Output "agent-bridge $version is ready in $Folder"
