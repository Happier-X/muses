param(
    [Parameter(Mandatory)][string]$Version
)

$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path -Parent $PSScriptRoot
$out = Join-Path $repoRoot "windows-nsh/.nsh/release/$Version"
$bundle = Join-Path $out 'rust-bundle'
$iscc = Get-Command ISCC.exe -ErrorAction SilentlyContinue
$isccPath = if ($iscc) { $iscc.Source } else {
    Join-Path ${env:ProgramFiles(x86)} 'Inno Setup 6/ISCC.exe'
}

Push-Location $repoRoot
try {
    & nsh package --target windows --app-version $Version --out $bundle windows-nsh
    if ($LASTEXITCODE -ne 0) { throw 'NSH Windows 打包失败' }

    $payload = (Get-ChildItem -LiteralPath $bundle -Recurse -Filter Muses.exe -File |
        Select-Object -First 1).DirectoryName
    if (-not $payload) { throw 'NSH 打包目录中缺少 Muses.exe' }

    & (Join-Path $PSScriptRoot 'package-engine.ps1') -Version $Version
    $engine = Join-Path $repoRoot 'windows-nsh/engine'
    $payloadEngine = Join-Path $payload 'engine'
    New-Item -ItemType Directory -Path $payloadEngine -Force | Out-Null
    Copy-Item -LiteralPath (Join-Path $engine 'MusesEngine') -Destination $payloadEngine -Recurse -Force

    $defines = "/DAppVersion=$Version", "/DPayloadPath=$payload", "/DOutputPath=$out"
    & $isccPath @defines (Join-Path $PSScriptRoot 'muses-windows.iss')
    if ($LASTEXITCODE -ne 0) { throw 'Inno Setup 打包失败' }
}
finally {
    Pop-Location
}
