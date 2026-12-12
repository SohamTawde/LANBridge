[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot
$dist = Join-Path $root 'dist'
$downloads = Join-Path $root 'website/downloads'
New-Item -ItemType Directory -Force $downloads | Out-Null
$packages = @('LANBridge-Windows.zip','LANBridge-Android.apk')
$checksums = foreach ($name in $packages) {
    $source = Join-Path $dist $name
    $zip = [IO.Compression.ZipFile]::OpenRead($source)
    try {
        $required = if ($name.EndsWith('.apk')) {
            @('AndroidManifest.xml','assets/mobile/index.html','assets/mobile/app.js','assets/mobile/style.css')
        } else {
            @('LANBridge.exe','LANBridge.exe.manifest')
        }
        foreach ($entry in $required) {
            if (!$zip.GetEntry($entry)) { throw "Missing $entry in $name" }
        }
    } finally { $zip.Dispose() }
    $hash = (Get-FileHash -LiteralPath $source -Algorithm SHA256).Hash
    $target = Join-Path $downloads $name
    Copy-Item -LiteralPath $source -Destination $target -Force
    if ((Get-FileHash -LiteralPath $target).Hash -ne $hash) { throw "Copy failed for $name" }
    "$($hash.ToLowerInvariant())  $name"
}
$checksums | Set-Content (Join-Path $dist 'SHA256SUMS') -Encoding ascii
Copy-Item -LiteralPath (Join-Path $dist 'SHA256SUMS') -Destination $downloads -Force
