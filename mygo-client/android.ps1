param(
    [string]$Ndk,
    [ValidateSet('arm64', 'arm', 'amd64')]
    [string[]]$Architectures = @('arm64')
)
$ErrorActionPreference = 'Stop'
if (!$Ndk) {
    $sdk = if ($env:ANDROID_HOME) { $env:ANDROID_HOME } elseif ($env:ANDROID_SDK_ROOT) { $env:ANDROID_SDK_ROOT }
    elseif ($IsWindows) { Join-Path $env:LOCALAPPDATA 'Android/Sdk' }
    else { throw '请指定 -Ndk 或设置 ANDROID_HOME' }
    $Ndk = Join-Path $sdk 'ndk/29.0.13846066'
}
$ndkHost = if ($IsWindows) { 'windows-x86_64' } elseif ($IsLinux) { 'linux-x86_64' }
else { throw '本脚本支持 Windows 和 Linux' }
$clangName = if ($IsWindows) { 'clang.exe' } else { 'clang' }
$clang = Join-Path $Ndk "toolchains/llvm/prebuilt/$ndkHost/bin/$clangName"
if (!(Test-Path -LiteralPath $clang -PathType Leaf)) { throw "找不到 NDK 编译器：$clang" }
$targets = @{
    arm64 = @{ ABI = 'arm64-v8a'; Triple = 'aarch64-linux-android' }
    arm = @{ ABI = 'armeabi-v7a'; Triple = 'armv7a-linux-androideabi' }
    amd64 = @{ ABI = 'x86_64'; Triple = 'x86_64-linux-android' }
}
# 交叉编译只在脚本内生效，避免后续桌面测试误用安卓目标。
$previousEnvironment = @{}
foreach ($key in 'GOOS', 'GOARCH', 'CGO_ENABLED', 'CGO_CFLAGS', 'CGO_LDFLAGS', 'CC') {
    $previousEnvironment[$key] = [Environment]::GetEnvironmentVariable($key, 'Process')
}
Push-Location $PSScriptRoot
try {
    $module = go list -m -f '{{.Dir}}' github.com/egoist/mygo
    if ($LASTEXITCODE -ne 0 -or !$module) { throw '请先运行 go mod download' }
    $source = Join-Path $module 'internal/mobile/android/mygo/src/main/java/dev/mygo'
    $out = Join-Path $PSScriptRoot '../app/build/mygo'
    $hostDir = Join-Path $out 'host'
    New-Item -ItemType Directory -Force -Path $hostDir | Out-Null
    # 官方构建工具也会用应用自己的插件注册函数替换占位文件。
    Get-ChildItem $source -Filter '*.kt' | Where-Object Name -ne 'PluginRegistry.kt' | Copy-Item -Destination $hostDir -Force
    if (!(Test-Path "$hostDir/MyGoActivity.kt")) { throw '找不到 MyGo 安卓宿主源码' }
    $env:GOOS = 'android'
    $env:CGO_ENABLED = '1'
    # 按函数和数据分节，让链接器剔除未引用的 SQLite 代码，保留 16 KiB 页对齐。
    $env:CGO_CFLAGS = '-Os -ffunction-sections -fdata-sections'
    # 最低支持 API 29，压缩重定位表时仍需使用安卓旧版 RELR 标签。
    $env:CGO_LDFLAGS = '-Wl,--gc-sections,-z,max-page-size=16384,--pack-dyn-relocs=android+relr,--use-android-relr-tags'
    foreach ($arch in $Architectures) {
        $target = $targets[$arch]
        $lib = Join-Path $out "jniLibs/$($target.ABI)"
        New-Item -ItemType Directory -Force -Path $lib | Out-Null
        $env:GOARCH = $arch
        $env:CC = '"' + $clang + '" --target=' + $target.Triple + '29'
        go build -trimpath -tags sqlite_omit_load_extension,mygo_noinspector -buildmode=c-shared -ldflags '-s -w' -o "$lib/libmygoapp.so" .
        if ($LASTEXITCODE -ne 0) { throw "Android $($target.ABI) 原生库编译失败" }
    }
} finally {
    Pop-Location
    foreach ($key in $previousEnvironment.Keys) {
        [Environment]::SetEnvironmentVariable($key, $previousEnvironment[$key], 'Process')
    }
}
