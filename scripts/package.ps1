# Build from a clean checkout with Go 1.27.5+ on PATH.
[CmdletBinding()]
param([string]$Go = 'go')
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$out = Join-Path $root 'dist'
$previous = @($env:GOOS, $env:GOARCH, $env:CGO_ENABLED)
Push-Location $root
try {
    New-Item -ItemType Directory -Path $out -Force | Out-Null
    $env:CGO_ENABLED = '0'
    $checksums = foreach ($target in 'windows/amd64','linux/amd64','linux/arm64') {
        $env:GOOS, $env:GOARCH = $target.Split('/')
        $name = "lanbridge-$($env:GOOS)-$($env:GOARCH)"
        if ($env:GOOS -eq 'windows') { $name += '.exe' }
        $path = Join-Path $out $name
        & $Go build -trimpath -ldflags '-s -w' -o $path ./cmd/lanbridge
        if ($LASTEXITCODE) { throw "Build failed for $target" }
        $hash = (Get-FileHash -Algorithm SHA256 -LiteralPath $path).Hash.ToLowerInvariant()
        "$hash  $name"
    }
    $checksums | Set-Content -Encoding ascii -LiteralPath (Join-Path $out 'SHA256SUMS')
} finally {
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $previous
    Pop-Location
}
