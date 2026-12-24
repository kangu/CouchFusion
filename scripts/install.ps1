$ErrorActionPreference = "Stop"

$repo = "kangu/CouchFusion"
$installDir = Join-Path $env:USERPROFILE ".couchfusion\bin"
$binaryName = "couchfusion.exe"

function Write-Log($message) {
    Write-Host "[couchfusion installer] $message"
}

function Get-Architecture {
    if ([Environment]::Is64BitOperatingSystem) {
        return "amd64"
    }
    throw "Unsupported architecture. couchfusion releases are provided for 64-bit Windows only."
}

function Get-LatestVersion {
    $release = Invoke-WebRequest -Uri "https://api.github.com/repos/$repo/releases/latest" -UseBasicParsing
    $json = $release.Content | ConvertFrom-Json
    return $json.tag_name
}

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

$arch = Get-Architecture
$assetName = "couchfusion_windows_$arch.zip"
$baseUrl = "https://github.com/$repo/releases/download/$version"

Write-Log "Installing couchfusion $version for windows/$arch"

New-Item -ItemType Directory -Force -Path $installDir | Out-Null
$binaryPath = Join-Path $installDir $binaryName
$temp = Join-Path $installDir (".install." + [Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $temp | Out-Null
try {
    $tempZip = Join-Path $temp $assetName
    Invoke-WebRequest -Uri "$baseUrl/$assetName" -OutFile $tempZip -UseBasicParsing
    if ($candidate) {
        $manifest = Join-Path $temp "SHA256SUMS"
        Invoke-WebRequest -Uri "$baseUrl/SHA256SUMS" -OutFile $manifest -UseBasicParsing
        $hash = (Get-FileHash -LiteralPath $tempZip -Algorithm SHA256).Hash
        $lines = @(Get-Content -LiteralPath $manifest | Where-Object { $_ -match "^\S+\s+$([regex]::Escape($assetName))$" })
        if ($lines.Count -ne 1 -or ($lines[0] -split '\s+')[0] -ne $hash) {
            throw "Checksum mismatch for $assetName."
        }
    }

    $unpacked = Join-Path $temp 'unpacked'
    Expand-Archive -LiteralPath $tempZip -DestinationPath $unpacked
    $staged = Join-Path $unpacked $binaryName
    if ((Get-Item -LiteralPath $staged).Length -eq 0) { throw "Empty executable." }
    if ($candidate -and -not [Text.Encoding]::ASCII.GetString([IO.File]::ReadAllBytes($staged)).Contains("CouchFusion[$version]")) {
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

Write-Log "Done!"
