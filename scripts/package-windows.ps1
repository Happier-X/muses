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
    # 主窗口和桌面歌词均使用原生视图，无需内置浏览器或界面检查器。
    $tags = 'mygo_noinspector,mygo_nowebview'
    & go -C mygo-client build -mod=readonly -trimpath -tags $tags -ldflags "-s -w -funcalign=8 -H=windowsgui -X main.windowsReleaseVersion=$Version" -o (Join-Path $payload 'Muses.exe') .
    if ($LASTEXITCODE -ne 0) { throw 'MyGo Windows 构建失败' }

    $sources = Join-Path $repoRoot 'core/lxsdk/src/jvmShared/resources/lxscripts'
    if (-not (Test-Path -LiteralPath (Join-Path $sources 'index.tsv'))) { throw '内置音源索引缺失' }
    Copy-Item -LiteralPath $sources -Destination $payload -Recurse -Force
    & (Join-Path $PSScriptRoot 'package-decoder.ps1') -BuildDir (Join-Path $repoRoot 'mygo-client/build/decoder') -Destination (Join-Path $payload 'decoder')

    # 测试程序与客户端并列，确保使用随包的解码器，避免误测开发机上的完整版本。
    $test = Join-Path $payload 'decoder.test.exe'
    try {
        & go -C mygo-client test -c -mod=readonly -tags $tags -o $test .
        if ($LASTEXITCODE -ne 0) { throw '解码器测试编译失败' }
        & $test '-test.run' '^TestDecoderPlaybackAndSeek$' '-test.timeout' '45s'
        if ($LASTEXITCODE -ne 0) { throw '随包解码器播放或跳转失败' }
    } finally {
        Remove-Item -LiteralPath $test -ErrorAction SilentlyContinue
    }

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
