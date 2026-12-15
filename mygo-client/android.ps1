param([string]$Ndk = "$env:LOCALAPPDATA\Android\Sdk\ndk\29.0.13846066")
$ErrorActionPreference = 'Stop'
Push-Location $PSScriptRoot
try {
    $module = go list -m -f '{{.Dir}}' github.com/egoist/mygo
    if (!$module) { throw '请先运行 go mod download' }
    $source = Join-Path $module 'internal/mobile/android/mygo/src/main/java/dev/mygo'
    $out = Join-Path $PSScriptRoot '../app/build/mygo'
    $lib = Join-Path $out 'jniLibs/arm64-v8a'
    $hostDir = Join-Path $out 'host'
    New-Item -ItemType Directory -Force -Path $lib,$hostDir | Out-Null
    # 官方构建工具也会用应用自己的插件注册函数替换占位文件。
    Get-ChildItem $source -Filter '*.kt' | Where-Object Name -ne 'PluginRegistry.kt' | Copy-Item -Destination $hostDir -Force
    if (!(Test-Path "$hostDir/MyGoActivity.kt")) { throw '找不到 MyGo 安卓宿主源码' }
    $env:GOOS = 'android'
    $env:GOARCH = 'arm64'
    $env:CGO_ENABLED = '1'
    $env:CC = '"' + (Join-Path $Ndk 'toolchains/llvm/prebuilt/windows-x86_64/bin/clang.exe') + '" --target=aarch64-linux-android29'
    $env:CGO_LDFLAGS = '-Wl,-z,max-page-size=16384'
    go build -buildmode=c-shared -ldflags '-s -w' -o "$lib/libmygoapp.so" .
    if ($LASTEXITCODE) { throw 'Android 原生库编译失败' }
} finally {
    Pop-Location
}
