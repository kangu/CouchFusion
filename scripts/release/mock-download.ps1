# Run in a disposable profile only. Serve local files using the exact download URLs.
$ErrorActionPreference = 'Stop'
if (-not $env:CF_TEST_DIST -or $env:COUCHFUSION_SKIP_PATH -ne '1') { throw 'Missing test environment.' }
function Invoke-WebRequest {
    param([string] $Uri, [string] $OutFile, [switch] $UseBasicParsing, [string] $Method)
    $releases = 'https://github.com/kangu/CouchFusion/releases'
    $tag = $env:COUCHFUSION_VERSION
    if (-not $tag) {
        $tag = $env:CF_TEST_LATEST
        if ($Uri -eq "$releases/latest" -and $Method -eq 'Head') {
            $target = [uri]"$releases/tag/$tag"
            if ($PSVersionTable.PSVersion.Major -lt 6) {
                return @{ BaseResponse = @{ ResponseUri = $target } }
            }
            return @{ BaseResponse = @{ RequestMessage = @{ RequestUri = $target } } }
        }
    }
    $prefix = "$releases/download/$tag/"
    if (-not $Uri.StartsWith($prefix)) { throw "Unexpected request" }
    $asset = $Uri.Substring($prefix.Length)
    if ($asset -notin @('couchfusion_windows_amd64.zip', 'SHA256SUMS')) { throw 'Unexpected asset' }
    Copy-Item -LiteralPath (Join-Path $env:CF_TEST_DIST $asset) -Destination $OutFile
    if ($asset -eq 'SHA256SUMS' -and $env:CF_TEST_BAD_HASH) {
        Set-Content -LiteralPath $OutFile -Value (('0' * 64) + '  ' + $env:CF_TEST_FILE) -Encoding ASCII
    }
}
& (Join-Path $PSScriptRoot '../install.ps1')
