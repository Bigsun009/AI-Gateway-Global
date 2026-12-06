[CmdletBinding()]
param([string]$Directory = (Get-Location).Path)
$ErrorActionPreference = 'Stop'
$root = (Resolve-Path -LiteralPath $Directory).ProviderPath
$meta = Get-Content -LiteralPath (Join-Path $PSScriptRoot 'DevKit-Transfer.json') -Raw -Encoding UTF8 | ConvertFrom-Json
if ($meta.file -ne 'AI-DevKit-0.5.3-Full.zip' -or $meta.parts.Count -ne 6) { throw 'Неверный манифест передачи.' }
$target = Join-Path $root $meta.file
if (Test-Path -LiteralPath $target) {
    if ((Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash -ieq $meta.sha256) { Write-Output "Архив уже восстановлен: $target"; return }
    throw 'Целевой файл уже существует и не совпадает с контрольной суммой. Он не будет перезаписан.'
}
Add-Type -AssemblyName System.IO.Compression.FileSystem
function Open-DevKitPart($part) {
    $raw = Join-Path $root $part.file
    if (Test-Path -LiteralPath $raw -PathType Leaf) {
        $f = [IO.File]::OpenRead($raw)
        if ($f.Length -ne [int64]$part.bytes) { $f.Dispose(); throw "Неверный размер: $($part.file)" }
        return [PSCustomObject]@{ Stream = $f; Archive = $null }
    }
    $wrapper = Join-Path $root $part.transfer_file
    if (-not (Test-Path -LiteralPath $wrapper -PathType Leaf)) { throw "Отсутствует часть $($part.transfer_file)" }
    $arc = [IO.Compression.ZipFile]::OpenRead($wrapper)
    try {
        if ($arc.Entries.Count -ne 1 -or $arc.Entries[0].FullName -cne $part.file -or $arc.Entries[0].Length -ne [int64]$part.bytes) { throw "Неверное содержимое: $($part.transfer_file)" }
        return [PSCustomObject]@{ Stream = $arc.Entries[0].Open(); Archive = $arc }
    } catch { $arc.Dispose(); throw }
}
function Close-DevKitPart($handle) {
    try { $handle.Stream.Dispose() } finally { if ($null -ne $handle.Archive) { $handle.Archive.Dispose() } }
}
$temp = Join-Path $root ($meta.file + '.' + [Guid]::NewGuid().ToString('N') + '.partial')
$ownTemp = $false
$stream = $null
try {
    $i = 0
    foreach ($part in $meta.parts) {
        $i++
        $expected = $meta.file + '.' + $i.ToString('000')
        if ($part.file -cne $expected) { throw 'Неверное имя части.' }
        $expectedTransfer = 'AI-DevKit-0.5.3-Transfer-' + $i.ToString('00') + '.zip'
        if ($part.transfer_file -cne $expectedTransfer) { throw 'Неверное имя транспортного ZIP.' }
        $handle = Open-DevKitPart $part
        try {
            if ((Get-FileHash -InputStream $handle.Stream -Algorithm SHA256).Hash -ine $part.sha256) { throw "Ошибка SHA-256: $expected" }
        } finally { Close-DevKitPart $handle }
        Write-Progress -Activity 'Проверка частей DevKit' -Status "$i из 6" -PercentComplete ($i * 100 / 6)
    }
    Write-Progress -Activity 'Проверка частей DevKit' -Completed
    $stream = [System.IO.File]::Open($temp, [System.IO.FileMode]::CreateNew, [System.IO.FileAccess]::Write, [System.IO.FileShare]::None)
    $ownTemp = $true
    $done = [int64]0
    foreach ($part in $meta.parts) {
        $handle = Open-DevKitPart $part
        try { $handle.Stream.CopyTo($stream, 1048576) } finally { Close-DevKitPart $handle }
        $done += [int64]$part.bytes
        Write-Progress -Activity 'Объединение DevKit' -Status "$done / $($meta.bytes) байт" -PercentComplete ($done * 100.0 / [int64]$meta.bytes)
    }
    $stream.Flush($true); $stream.Dispose(); $stream = $null
    Write-Progress -Activity 'Объединение DevKit' -Completed
    if ((Get-Item -LiteralPath $temp).Length -ne [int64]$meta.bytes -or (Get-FileHash -LiteralPath $temp -Algorithm SHA256).Hash -ine $meta.sha256) { throw 'Контрольная сумма восстановленного ZIP не совпадает.' }
    [System.IO.File]::Move($temp, $target)
    $ownTemp = $false
    Write-Output "Готово: $target"
    Write-Output "SHA-256: $($meta.sha256)"
} finally {
    if ($null -ne $stream) { $stream.Dispose() }
    if ($ownTemp -and (Test-Path -LiteralPath $temp -PathType Leaf)) { Remove-Item -LiteralPath $temp -ErrorAction SilentlyContinue }
}
