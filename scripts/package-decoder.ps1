param(
    [Parameter(Mandatory)][string]$BuildDir,
    [Parameter(Mandatory)][string]$Destination
)

$ErrorActionPreference = 'Stop'
$release = 'autobuild-2026-12-15-12-47'
$archiveName = 'ffmpeg-n8.1.4-24-ge1b5b997de-win64-lgpl-shared-8.1.zip'
$expectedHash = '6684797693953d52ce21d7a52e5a20233bcdd9e5fd9535f5c172ce694c5b4928'
$archive = Join-Path $BuildDir $archiveName
$download = "https://github.com/FFmpeg-Builds/FFmpeg-Builds/releases/download/$release/$archiveName"
if (-not (Test-Path -LiteralPath $archive) -or (Get-FileHash -LiteralPath $archive).Hash -ne $expectedHash) {
    Invoke-WebRequest -Uri $download -OutFile $archive -TimeoutSec 180
}
if ((Get-FileHash -LiteralPath $archive).Hash -ne $expectedHash) {
    throw 'FFmpeg 压缩包校验失败'
}

$extracted = Join-Path $BuildDir 'ffmpeg-extracted'
Expand-Archive -LiteralPath $archive -DestinationPath $extracted -Force
$distribution = Join-Path $extracted ([IO.Path]::GetFileNameWithoutExtension($archiveName))
$bin = Join-Path $distribution 'bin'
$license = Join-Path $distribution 'LICENSE.txt'
New-Item -ItemType Directory -Path $Destination -Force | Out-Null
Copy-Item -LiteralPath (Join-Path $bin 'ffmpeg.exe'), (Join-Path $bin 'ffprobe.exe'), $license -Destination $Destination
Get-ChildItem -LiteralPath $bin -File -Filter '*.dll' | Copy-Item -Destination $Destination
@"
FFmpeg 解码组件，使用 LGPL 共享库构建
二进制发布包：$download
对应源码：https://github.com/FFmpeg/FFmpeg/archive/e1b5b997dee0661170964a965341a55672c39dcf.tar.gz
构建脚本：https://github.com/FFmpeg-Builds/FFmpeg-Builds/tree/0b392d468c422feddf541738819e53fcc5a857c4
"@ | Set-Content -LiteralPath (Join-Path $Destination 'FFmpeg-来源.txt') -Encoding utf8
