param(
    [Parameter(Mandatory)][ValidatePattern('^[0-9]+\.[0-9]+\.[0-9]+$')][string]$Version
)

$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.IO.Compression.FileSystem
$abis = @('arm64-v8a', 'armeabi-v7a', 'x86_64')
$report = @('### 安卓安装包体积（MiB）', '', '| 安装包 | 总计 | 字节码 | 原生库 | 其中 MyGo |', '|---|---:|---:|---:|---:|')
foreach ($channel in 'muses', 'miui') {
    $dir = "app/build/outputs/apk/$channel/release"
    $metadata = Get-Content "$dir/output-metadata.json" -Raw -Encoding utf8 | ConvertFrom-Json
    $prefix = "muses-v$Version"
    if ($channel -eq 'miui') { $prefix += '-mi' }
    foreach ($abi in @('universal') + $abis) {
        $outputs = @($metadata.elements | Where-Object {
            if ($abi -eq 'universal') { $_.filters.Count -eq 0 }
            else { $_.filters.Count -eq 1 -and $_.filters[0].filterType -eq 'ABI' -and $_.filters[0].value -eq $abi }
        })
        if ($outputs.Count -ne 1) { throw "$channel 缺少唯一的 $abi 安装包" }
        $file = Get-Item -LiteralPath (Join-Path $dir $outputs[0].outputFile)
        $name = if ($abi -eq 'universal') { "$prefix.apk" } else { "$prefix-$abi.apk" }
        $expected = if ($abi -eq 'universal') { $abis } else { @($abi) }
        $zip = [IO.Compression.ZipFile]::OpenRead($file.FullName)
        try {
            $native = 0
            $mygo = 0
            $dex = 0
            foreach ($entry in $zip.Entries) {
                if ($entry.FullName -match '^classes[0-9]*.dex$') {
                    if ($entry.CompressedLength -ge $entry.Length) { throw "$name 的 $($entry.FullName) 未压缩" }
                    $dex += $entry.CompressedLength
                }
                if ($entry.FullName -notmatch '^lib/([^/]+)/') { continue }
                if ($Matches[1] -notin $expected) { throw "$name 包含多余架构 $($entry.FullName)" }
                $native += $entry.CompressedLength
            }
            foreach ($arch in $expected) {
                $lib = $zip.GetEntry("lib/$arch/libmygoapp.so")
                if (!$lib.Length) { throw "$name 缺少 $arch 的 MyGo 原生库" }
                if ($lib.CompressedLength -ge $lib.Length) { throw "$name 的 $arch MyGo 原生库未压缩" }
                $mygo += $lib.CompressedLength
            }
            if (!$zip.GetEntry('classes.dex')) { throw "$name 缺少主字节码文件" }
            $report += '| {0} | {1:F2} | {2:F2} | {3:F2} | {4:F2} |' -f $name, ($file.Length / 1MB), ($dex / 1MB), ($native / 1MB), ($mygo / 1MB)
        } finally {
            $zip.Dispose()
        }
        Copy-Item -LiteralPath $file.FullName -Destination $name
    }
}
$report
if ($env:GITHUB_STEP_SUMMARY) { $report | Add-Content $env:GITHUB_STEP_SUMMARY -Encoding utf8 }
