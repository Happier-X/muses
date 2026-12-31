param(
    [Parameter(Mandatory)][ValidatePattern('^[0-9]+\.[0-9]+\.[0-9]+$')][string]$Version
)

$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path -Parent $PSScriptRoot
$release = "mygo-client/build/release/$Version"
$out = Join-Path $repoRoot $release
$payload = Join-Path $out 'payload'
$iscc = Get-Command ISCC.exe -ErrorAction SilentlyContinue
$isccPath = if ($iscc) { $iscc.Source } else {
    Join-Path ${env:ProgramFiles(x86)} 'Inno Setup 6/ISCC.exe'
}

Push-Location $repoRoot
try {
    New-Item -ItemType Directory -Path $payload -Force | Out-Null
    # 减少函数间的填充字节，保留编译器内联优化。
    & go -C mygo-client build -mod=readonly -trimpath -ldflags "-s -w -funcalign=8 -H=windowsgui -X main.windowsReleaseVersion=$Version" -o (Join-Path $payload 'Muses.exe') .
    if ($LASTEXITCODE -ne 0) { throw 'MyGo Windows 构建失败' }

    $sources = Join-Path $repoRoot 'core/lxsdk/src/jvmShared/resources/lxscripts'
    if (-not (Test-Path -LiteralPath (Join-Path $sources 'index.tsv'))) { throw '内置音源索引缺失' }
    Copy-Item -LiteralPath $sources -Destination $payload -Recurse -Force
    & (Join-Path $PSScriptRoot 'package-decoder.ps1') -BuildDir $out -Destination (Join-Path $payload 'decoder')

    $defines = "/DAppVersion=$Version", "/DPayloadPath=$payload", "/DOutputPath=$out"
    & $isccPath @defines (Join-Path $PSScriptRoot 'muses-windows.iss')
    if ($LASTEXITCODE -ne 0) { throw 'Inno Setup 打包失败' }

    $installer = Get-Item "$out/Muses-v$Version-setup.exe"
    $client = Get-Item "$payload/Muses.exe"
    $decoder = (Get-ChildItem "$payload/decoder" -File | Measure-Object Length -Sum).Sum
    $report = 'Windows 安装包 {0:F2} MiB，解压后主程序 {1:F2} MiB，解码组件 {2:F2} MiB。' -f ($installer.Length / 1MB), ($client.Length / 1MB), ($decoder / 1MB)
    $report
    if ($env:GITHUB_STEP_SUMMARY) { $report | Add-Content $env:GITHUB_STEP_SUMMARY -Encoding utf8 }
}
finally {
    Pop-Location
}
