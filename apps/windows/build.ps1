[CmdletBinding()]
param([string]$Go = 'go', [string]$AccountOrigin = '')
$ErrorActionPreference='Stop'
$root=(Resolve-Path (Join-Path $PSScriptRoot '../..')).Path
$dist=Join-Path $root 'dist'
$folder=Join-Path $dist 'LANBridge-Desktop'
New-Item -ItemType Directory -Force $folder | Out-Null
$prev=@($env:GOOS,$env:GOARCH,$env:CGO_ENABLED)
Push-Location $root
try {
    $env:GOOS='windows'
    $env:GOARCH='amd64'
    $env:CGO_ENABLED='0'
    $account=Join-Path $PSScriptRoot 'frontend/account'
    New-Item -ItemType Directory -Force $account | Out-Null
    Copy-Item -Path "$root/accounts/public/*.js","$root/accounts/public/account.css" -Destination $account -Force
    $flags = '-H windowsgui'
    if ($AccountOrigin) {
        if ($AccountOrigin -cnotmatch '^https://[a-zA-Z0-9.-]+(:[0-9]{1,5})?$') { throw 'Expected an HTTPS account origin' }
        $flags += " -X main.accountOrigin=$AccountOrigin"
    }
    & $Go build -tags production -trimpath -ldflags $flags -o "$folder/LANBridge.exe" ./apps/windows
    if($LASTEXITCODE){throw 'Windows build failed'}
    Copy-Item -LiteralPath "$PSScriptRoot/LANBridge.exe.manifest" -Destination $folder -Force
    Compress-Archive -LiteralPath "$folder/LANBridge.exe","$folder/LANBridge.exe.manifest" -DestinationPath "$dist/LANBridge-Windows.zip" -Force
} finally {
    $env:GOOS,$env:GOARCH,$env:CGO_ENABLED=$prev
    Pop-Location
}
