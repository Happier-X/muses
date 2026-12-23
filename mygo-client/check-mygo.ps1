$ErrorActionPreference = 'Stop'
Push-Location $PSScriptRoot
try {
    $module = go list -m -f '{{.Dir}}' github.com/egoist/mygo
    if ($LASTEXITCODE -ne 0 -or !$module) { throw '请先运行 go mod download' }

    # 用项目锁定的框架及其校验和编译官方检查器，不把命令行工具的依赖写入应用。
    $work = Join-Path ([IO.Path]::GetTempPath()) ("muses-mygo-" + [guid]::NewGuid().ToString('N'))
    $mod = "$work.mod"
    $sum = "$work.sum"
    try {
        Copy-Item -LiteralPath go.mod -Destination $mod
        $checksums = @(Get-Content -LiteralPath go.sum) + @(Get-Content -LiteralPath (Join-Path $module 'go.sum'))
        [IO.File]::WriteAllLines($sum, [string[]]$checksums)
        go run "-modfile=$mod" -mod=mod github.com/egoist/mygo/cmd/mygo vet .
        if ($LASTEXITCODE -ne 0) { throw 'MyGo 原生界面检查失败' }
    } finally {
        Remove-Item -LiteralPath $mod,$sum -ErrorAction SilentlyContinue
    }
} finally {
    Pop-Location
}
