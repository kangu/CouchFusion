# Run in a disposable profile only. Serve local files using the exact download URLs.
$ErrorActionPreference = 'Stop'
if (-not $env:CF_TEST_DIST -or $env:COUCHFUSION_SKIP_PATH -ne '1') { throw 'Missing test environment.' }
function Invoke-WebRequest {
    param([string] $Uri, [string] $OutFile, [switch] $UseBasicParsing)
    if (-not $env:COUCHFUSION_VERSION) {
        if ($Uri -eq 'https://api.github.com/repos/kangu/CouchFusion/releases/latest') {
            return @{ Content = '{"id":42,"author":{"login":"fixture"},"tag_name":"0.6.0","assets":[]}' }
        }
        if ($Uri -ne 'https://github.com/kangu/CouchFusion/releases/download/0.6.0/couchfusion_windows_amd64.zip') {
            throw 'Unexpected stable asset'
        }
        Compress-Archive -LiteralPath (Join-Path $env:CF_TEST_STABLE 'couchfusion.exe') -DestinationPath $OutFile
        return
    }
    $prefix = "https://github.com/kangu/CouchFusion/releases/download/$env:COUCHFUSION_VERSION/"
    if (-not $Uri.StartsWith($prefix)) { throw "Unexpected request" }
    $asset = $Uri.Substring($prefix.Length)
    if ($asset -notin @('couchfusion_windows_amd64.zip', 'SHA256SUMS')) { throw 'Unexpected asset' }
    Copy-Item -LiteralPath (Join-Path $env:CF_TEST_DIST $asset) -Destination $OutFile
    if ($asset -eq 'SHA256SUMS' -and $env:CF_TEST_BAD_HASH) {
        Set-Content -LiteralPath $OutFile -Value 'bad checksum' -Encoding ASCII
    }
}
& (Join-Path $PSScriptRoot '../install.ps1')
