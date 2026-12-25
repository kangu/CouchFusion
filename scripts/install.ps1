$ErrorActionPreference = "Stop"

$releases = "https://github.com/kangu/CouchFusion/releases"
$installDir = Join-Path $env:USERPROFILE ".couchfusion\bin"
$binaryName = "couchfusion.exe"

function Write-Log($message) {
    Write-Host "[couchfusion installer] $message"
}

function Get-Architecture {
    # Check the native CPU first when launched by a 32-bit shell.
    $cpu = $env:PROCESSOR_ARCHITEW6432
    if (-not $cpu) { $cpu = $env:PROCESSOR_ARCHITECTURE }
    if ($cpu -eq 'AMD64') { return 'amd64' }
    throw "Unsupported Windows architecture '$cpu'. CouchFusion publishes a Windows x64 build."
}

function Get-LatestVersion {
    # Resolve Latest once so the archive and manifest use the same tag.
    $response = Invoke-WebRequest -Uri "$releases/latest" -Method Head -UseBasicParsing
    $url = if ($PSVersionTable.PSVersion.Major -lt 6) {
        $response.BaseResponse.ResponseUri.AbsoluteUri
    } else {
        $response.BaseResponse.RequestMessage.RequestUri.AbsoluteUri
    }
    $prefix = "$releases/tag/"
    if (-not $url -or -not $url.StartsWith($prefix, [StringComparison]::Ordinal)) {
        throw "Could not resolve $releases/latest. Check GitHub or set COUCHFUSION_VERSION."
    }
    return $url.Substring($prefix.Length)
}

function Save-ReleaseAsset($name, $destination) {
    try {
        Invoke-WebRequest -Uri "$baseUrl/$name" -OutFile $destination -UseBasicParsing
    } catch {
        throw "Could not download $baseUrl/$name. Check the release assets and retry. $_"
    }
}

$arch = Get-Architecture
$version = $env:COUCHFUSION_VERSION
if (-not $version) {
    Write-Log "Discovering latest release..."
    $version = Get-LatestVersion
}

if (-not $version) {
    throw "Unable to determine release version. Set COUCHFUSION_VERSION and retry."
}

$number = '(0|[1-9][0-9]*)'
$stable = $version -cmatch "\Av?$number[.]$number[.]$number\z"
$candidate = $version -cmatch "\Av$number[.]$number[.]$number-rc[.]$number\z"
if (-not $stable -and (-not $env:COUCHFUSION_VERSION -or -not $candidate)) {
    throw "Use a stable release or pin vX.Y.Z-rc.N explicitly."
}

$assetName = "couchfusion_windows_$arch.zip"
$baseUrl = "$releases/download/$version"
$verify = $version.StartsWith('v')

Write-Log "Installing couchfusion $version for windows/$arch"

New-Item -ItemType Directory -Force -Path $installDir | Out-Null
$binaryPath = Join-Path $installDir $binaryName
$temp = Join-Path $installDir (".install." + [Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $temp | Out-Null
try {
    $tempZip = Join-Path $temp $assetName
    Save-ReleaseAsset $assetName $tempZip
    if ($verify) {
        $manifest = Join-Path $temp "SHA256SUMS"
        Save-ReleaseAsset "SHA256SUMS" $manifest
        $hash = (Get-FileHash -LiteralPath $tempZip -Algorithm SHA256).Hash
        $lines = @(Get-Content -LiteralPath $manifest | Where-Object { $_ -match "^\S+\s+$([regex]::Escape($assetName))$" })
        if ($lines.Count -ne 1 -or ($lines[0] -split '\s+')[0] -ne $hash) {
            throw "Checksum mismatch for $assetName."
        }
        Write-Log "Verified SHA-256 for $assetName."
    } else {
        Write-Log "Legacy release $version has no required checksum manifest."
    }

    $unpacked = Join-Path $temp 'unpacked'
    Expand-Archive -LiteralPath $tempZip -DestinationPath $unpacked
    $staged = Join-Path $unpacked $binaryName
    if ((Get-Item -LiteralPath $staged).Length -eq 0) { throw "Empty executable." }
    if ($verify -and -not [Text.Encoding]::ASCII.GetString([IO.File]::ReadAllBytes($staged)).Contains("CouchFusion[$version]")) {
        throw "The downloaded launcher does not match $version."
    }
    if ([IO.File]::Exists($binaryPath)) {
        [IO.File]::Replace($staged, $binaryPath, (Join-Path $temp 'previous.exe'))
    } else {
        [IO.File]::Move($staged, $binaryPath)
    }
} finally {
    Remove-Item -LiteralPath $temp -Recurse -Force
}
Write-Log "Binary installed to $binaryPath"

$currentPath = [string][Environment]::GetEnvironmentVariable("PATH", [EnvironmentVariableTarget]::User)
if ($env:COUCHFUSION_SKIP_PATH -eq '1') {
    Write-Log "Skipped user PATH update."
}
elseif ($currentPath.Split(";") -notcontains $installDir) {
    $newPath = if ($currentPath) { "$currentPath;$installDir" } else { $installDir }
    [Environment]::SetEnvironmentVariable("PATH", $newPath, [EnvironmentVariableTarget]::User)
    Write-Log "Added $installDir to user PATH. Restart your terminal to use couchfusion."
}
else {
    Write-Log "$installDir already present in PATH."
}

Write-Log "Run now with & `"$binaryPath`""
