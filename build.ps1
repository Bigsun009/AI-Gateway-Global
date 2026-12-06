# Windows PowerShell 5.1. Offline build with the approved SDK and vendor tree.
param([Parameter(Mandatory=$true)][string]$GoExe)
$ErrorActionPreference = 'Stop'
$GoExe = (Get-Item -LiteralPath $GoExe -ErrorAction Stop).FullName
$Version = 'M3.14.29'
$Name = "AI-Gateway-Global $Version Preview Build"
$Parent = Split-Path -Parent $PSScriptRoot
$Output = Join-Path $Parent "AI-Gateway-Global.$Version.Preview.Build.zip"
if (Test-Path -LiteralPath $Output) { throw "Archive already exists: $Output" }
$Vars = @{'GOTOOLCHAIN'='local';'GOPROXY'='off';'GOSUMDB'='off';'GOWORK'='off';'GOFLAGS'='';'CGO_ENABLED'='0';'GOOS'='';'GOARCH'='';'GOAMD64'='';'GO111MODULE'='off';'GOCACHE'='';'GOTMPDIR'='';'GOMODCACHE'='';'GOTELEMETRY'='off';'GOENV'='off'}
$Old = @{}
$Stage = Join-Path ([System.IO.Path]::GetTempPath()) ('aigw-build-' + [Guid]::NewGuid().ToString('N'))
$Root = Join-Path $Stage $Name
$TempZip = Join-Path $Parent ('.aigw-' + [Guid]::NewGuid().ToString('N') + '.zip')
function Invoke-Go([string[]]$Arguments) {
    & $GoExe @Arguments
    if ($LASTEXITCODE -ne 0) { throw "Go command failed: $($Arguments -join ' ') (exit $LASTEXITCODE)" }
}
Push-Location -LiteralPath $PSScriptRoot
try {
    New-Item -ItemType Directory -Path $Root -ErrorAction Stop | Out-Null
    foreach ($Key in $Vars.Keys) { $Old[$Key] = [Environment]::GetEnvironmentVariable($Key, 'Process'); [Environment]::SetEnvironmentVariable($Key, $Vars[$Key], 'Process') }
    foreach ($Part in @('cache','tmp','modules')) { New-Item -ItemType Directory -Path (Join-Path $Stage $Part) | Out-Null }
    $env:GOCACHE = Join-Path $Stage 'cache'
    $env:GOTMPDIR = Join-Path $Stage 'tmp'
    $env:GOMODCACHE = Join-Path $Stage 'modules'
    $Detected = & $GoExe version
    if ($LASTEXITCODE -ne 0 -or $Detected -notmatch '^go version go1\.27\.4 windows/amd64$') { throw "Required Go 1.27.4 windows/amd64; found: $Detected" }
    Write-Host '[1/4] Verify vendored SDK'
    # Use the known source directory as an unused fallback when vendor exists.
    if (-not (Test-Path -LiteralPath (Join-Path $PSScriptRoot 'vendor') -PathType Container)) { throw 'Vendored SDK missing' }
    Invoke-Go @('run','tools/sdkcheck/main.go',$PSScriptRoot,'vendor')
    $env:GO111MODULE = 'on'
    $env:GOOS = 'windows'; $env:GOARCH = 'amd64'; $env:GOAMD64 = 'v1'
    Write-Host '[2/4] Run tests and vet'
    Invoke-Go @('test','-mod=vendor','-count=1','./...')
    Invoke-Go @('vet','-mod=vendor','./...')
    Write-Host '[3/4] Build Windows x64'
    $Exe = Join-Path $Root 'AI Gateway.exe'
    Invoke-Go @('build','-mod=vendor','-trimpath','-buildvcs=false','-ldflags=-H=windowsgui -buildid=','-o',$Exe,'./cmd/gateway')
    foreach ($File in @('gateway.example.cfg','gateway.model-only.example.cfg','LICENSE','THIRD_PARTY_NOTICES.md')) { Copy-Item -LiteralPath (Join-Path $PSScriptRoot $File) -Destination $Root }
    $Licenses = @{'internal/thirdparty/blake3'='blake3';'internal/thirdparty/zstd'='zstd';'vendor/github.com/myparsleycat/fairy'='github.com/myparsleycat/fairy';'vendor/golang.org/x/image'='golang.org/x/image';'vendor/golang.org/x/sys'='golang.org/x/sys'}
    foreach ($Source in $Licenses.Keys) {
        $Dest = Join-Path (Join-Path $Root 'Licenses') $Licenses[$Source]
        New-Item -ItemType Directory -Path $Dest -Force | Out-Null
        foreach ($File in @('LICENSE','NOTICE','PATENTS')) {
            $From = Join-Path (Join-Path $PSScriptRoot $Source) $File
            if (Test-Path -LiteralPath $From -PathType Leaf) { Copy-Item -LiteralPath $From -Destination $Dest }
            elseif ($File -eq 'LICENSE') { throw "Missing license: $From" }
        }
    }
    $AdditionalNotices = Join-Path (Join-Path $Root 'Licenses') 'Additional'
    New-Item -ItemType Directory -Path $AdditionalNotices -Force | Out-Null
    Copy-Item -Path (Join-Path $PSScriptRoot 'LICENSES/*') -Destination $AdditionalNotices -ErrorAction Stop
    $Digest = (Get-FileHash -LiteralPath $Exe -Algorithm SHA256).Hash.ToLowerInvariant()
    [IO.File]::WriteAllText((Join-Path $Root 'SHA256.txt'), "$Digest  AI Gateway.exe`n", [Text.Encoding]::ASCII)
    Write-Host '[4/4] Create verified build archive'
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    [IO.Compression.ZipFile]::CreateFromDirectory($Root,$TempZip,[IO.Compression.CompressionLevel]::Optimal,$true)
    # No overwrite; publish only after all steps completed.
    [IO.File]::Move($TempZip,$Output)
    Write-Host "Created: $Output"
} finally {
    foreach ($Key in $Old.Keys) { [Environment]::SetEnvironmentVariable($Key,$Old[$Key],'Process') }
    if (Test-Path -LiteralPath $TempZip) { Remove-Item -LiteralPath $TempZip -Force }
    if (Test-Path -LiteralPath $Stage) { Remove-Item -LiteralPath $Stage -Recurse -Force }
    Pop-Location
}
