# 打包播放引擎：:engine-host 的 installDist → jpackage app-image（自带精简 JRE）→ windows-nsh/engine
#
# 产物：
#   windows-nsh/engine/MusesEngine/MusesEngine.exe   引擎启动器（无控制台窗口）
#   windows-nsh/engine/MusesEngine/app/*.jar         引擎本身
#   windows-nsh/engine/MusesEngine/runtime/          精简 JRE（阶段 0 还带着 JVM，纯 Rust 化后不要了）
#   windows-nsh/engine/MusesEngine/app/muses-audio.exe  Rust 播放进程
#
# Rust 侧看护器按 <应用目录>/engine/MusesEngine/MusesEngine.exe 找它，所以 NSH 打包时要把
# windows-nsh/engine 整个目录带进应用包里。
#
# 用法：
#   pwsh -File scripts/package-engine.ps1 -Version 0.9.7
param(
    [string]$Version = '0.0.0',
    [string]$Destination = 'windows-nsh/engine'
)

$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path -Parent $PSScriptRoot
$engineLib = Join-Path $repoRoot 'engine-host/build/install/engine-host/lib'
$imageDir = Join-Path $repoRoot 'engine-host/build/jpackage'
$destDir = Join-Path $repoRoot $Destination
$packagedEngine = Join-Path $destDir 'MusesEngine'
$audioProject = Join-Path $repoRoot 'windows-nsh/audio-engine'
$audioTarget = Join-Path $repoRoot 'engine-host/build/rust-audio'

$jpackage = if ($env:JAVA_HOME) {
    Join-Path $env:JAVA_HOME 'bin/jpackage.exe'
} else {
    (Get-Command jpackage.exe -ErrorAction Stop).Source
}

Push-Location $repoRoot
try {
    & cargo build --release --locked --manifest-path (Join-Path $audioProject 'Cargo.toml') --target-dir $audioTarget
    if ($LASTEXITCODE -ne 0) { throw 'Rust 播放进程构建失败' }

    & (Join-Path $repoRoot 'gradlew.bat') ':engine-host:installDist' '--console=plain' '--no-daemon'
    if ($LASTEXITCODE -ne 0) { throw "gradlew :engine-host:installDist 失败" }

    $mainJar = (Get-ChildItem $engineLib -Filter 'engine-host*.jar' | Select-Object -First 1).Name
    if (-not $mainJar) { throw "没找到 engine-host 的 jar：$engineLib" }

    foreach ($directory in $imageDir, $packagedEngine) {
        if (Test-Path -LiteralPath $directory) {
            $resolved = (Resolve-Path -LiteralPath $directory).ProviderPath
            if (-not $resolved.StartsWith("$repoRoot\", [StringComparison]::OrdinalIgnoreCase)) {
                throw "打包清理目录超出仓库：$resolved"
            }
            Remove-Item -LiteralPath $resolved -Recurse -Force
        }
    }
    New-Item -ItemType Directory -Force -Path $imageDir, $destDir | Out-Null

    & $jpackage --type app-image `
        --name MusesEngine `
        --app-version $Version `
        --input $engineLib `
        --main-jar $mainJar `
        --main-class 'com.muses.player.engine.EngineHostKt' `
        --dest $imageDir `
        --java-options "-Dmuses.engine.version=$Version" `
        --java-options '-Djava.awt.headless=true' `
        --java-options '-Dmuses.audio.executable=$APPDIR/muses-audio.exe' `
        --add-modules 'java.desktop,java.logging,java.naming,java.sql,java.net.http,jdk.httpserver,jdk.crypto.ec,jdk.unsupported'
    if ($LASTEXITCODE -ne 0) { throw "jpackage 失败" }

    Copy-Item (Join-Path $imageDir 'MusesEngine') $destDir -Recurse
    Copy-Item -LiteralPath (Join-Path $audioTarget 'release/muses-audio.exe') -Destination (Join-Path $packagedEngine 'app')
    Write-Host "引擎镜像：$(Join-Path $packagedEngine 'MusesEngine.exe')"

}
finally {
    Pop-Location
}
