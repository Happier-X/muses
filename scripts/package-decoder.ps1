param(
    [Parameter(Mandatory)][string]$BuildDir,
    [Parameter(Mandatory)][string]$Destination
)

$ErrorActionPreference = 'Stop'
$commit = 'aa9f7a5289e6f597d472ac07999080a699975ce7'
$source = "https://codeload.github.com/FFmpeg/FFmpeg/tar.gz/$commit"
$script = Join-Path $PSScriptRoot 'build-decoder.sh'
# 源码、工具版本或编译选项改变时重新构建。不同应用版本可复用同一份解码组件。
$key = (Get-FileHash $PSCommandPath).Hash.Substring(0, 12) + (Get-FileHash $script).Hash.Substring(0, 12)
$cache = Join-Path $BuildDir $key

function Expand-DecoderDependency($Name, $Url, $Hash) {
    $archive = Join-Path $BuildDir "$Name-$Hash.pkg"
    if (!(Test-Path -LiteralPath $archive) -or (Get-FileHash $archive).Hash -ne $Hash) {
        Invoke-WebRequest -Uri $Url -OutFile $archive -TimeoutSec 300
        if ((Get-FileHash $archive).Hash -ne $Hash) { throw "$Name 压缩包校验失败" }
    }
    $folder = Join-Path $work $Name
    New-Item -ItemType Directory -Path $folder | Out-Null
    & tar.exe -xf $archive -C $folder
    if ($LASTEXITCODE -ne 0) { throw "$Name 解压失败" }
}

if (!(Test-Path -LiteralPath $cache)) {
    $bash = Join-Path (Split-Path (Split-Path (Get-Command git.exe).Source)) 'bin/bash.exe'
    if (!(Test-Path -LiteralPath $bash)) { throw '请安装 Git for Windows' }
    $work = Join-Path $BuildDir ([guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $work -Force | Out-Null
    try {
        Expand-DecoderDependency src $source '1a0e8576391ed5aa46b8071355d331c86e3b1236ba4dc462d6e443612c09ce9a'
        Expand-DecoderDependency compiler 'https://github.com/mstorsjo/llvm-mingw/releases/download/20261215/llvm-mingw-20261215-ucrt-x86_64.zip' '3a8a99a53ba23f48e8f9c41214e3170a97aeb1b0b7d9dd2eb4e2c514669a2797'
        Expand-DecoderDependency make 'https://repo.msys2.org/msys/x86_64/make-4.4.1-3-x86_64.pkg.tar.zst' 'af0bdba17f06fe037f0194069adaa31a8fe45f1a11381501896aea1fae37bd5d'
        Expand-DecoderDependency nasm 'https://www.nasm.us/pub/nasm/releasebuilds/2.16.03/win64/nasm-2.16.03-win64.zip' '3ee4782247bcb874378d02f7eab4e294a84d3d15f3f6ee2de2f47a46aa7226e6'
        Expand-DecoderDependency zlib 'https://repo.msys2.org/mingw/ucrt64/mingw-w64-ucrt-x86_64-zlib-1.3.2-3-any.pkg.tar.zst' '130e6ef04c654fc2150a177600aa5ed0035087665a893479d2c85ba7485d5704'
        Push-Location $work
        try {
            & $bash --noprofile --norc $script $commit.Substring(0, 10)
            if ($LASTEXITCODE -ne 0) { throw 'FFmpeg 编译失败' }
        } finally { Pop-Location }
        $bin = Join-Path $work 'bin'
        Copy-Item -LiteralPath "$work/src/FFmpeg-$commit/COPYING.LGPLv2.1" -Destination "$bin/LICENSE.txt"
        Copy-Item -LiteralPath "$work/zlib/ucrt64/share/licenses/zlib/LICENSE" -Destination "$bin/zlib-LICENSE.txt"
        Copy-Item -LiteralPath $script -Destination "$bin/build-decoder.sh.txt"
        Copy-Item -LiteralPath $PSCommandPath -Destination "$bin/package-decoder.ps1.txt"
        "FFmpeg 解码组件，LGPL 2.1 或更高版本，共享库构建。源码未修改。`n对应源码 $source`n同目录两个构建脚本去掉 .txt 后缀即可用于重新编译。" |
            Set-Content -LiteralPath "$bin/FFmpeg-来源.txt" -Encoding utf8
        Move-Item -LiteralPath $bin -Destination $cache
    } finally {
        Remove-Item -LiteralPath $work -Recurse -Force
    }
}

New-Item -ItemType Directory -Path $Destination -Force | Out-Null
# 同一版本重复打包时，旧版的两个库可能还留在暂存目录。
foreach ($old in 'avdevice-62.dll', 'swscale-9.dll') {
    $path = Join-Path $Destination $old
    if (Test-Path -LiteralPath $path -PathType Leaf) { Remove-Item -LiteralPath $path }
}
Get-ChildItem -LiteralPath $cache -File | Copy-Item -Destination $Destination -Force
foreach ($program in 'ffmpeg.exe', 'ffprobe.exe') {
    & (Join-Path $Destination $program) -version | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "$program 无法启动" }
}
