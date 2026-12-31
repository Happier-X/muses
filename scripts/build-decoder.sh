#!/usr/bin/env bash
set -euo pipefail

# 在独立构建目录中运行，工具和源码由打包脚本校验后解压。
export PATH="$PWD/compiler/llvm-mingw-20261215-ucrt-x86_64/bin:$PWD/nasm/nasm-2.16.03:$PWD/make/usr/bin:/usr/bin:$PATH"
mkdir -p obj lib
cp zlib/ucrt64/lib/libz.a lib/
cd obj

# 只输出双声道浮点 PCM 或原始封面。网络请求使用系统证书库。
bash ../src/FFmpeg-*/configure \
    --target-os=mingw32 --arch=x86_64 --cc=clang --enable-shared --disable-static \
    --disable-autodetect --disable-everything --disable-debug --disable-doc --disable-ffplay \
    --disable-avdevice --disable-swscale --enable-small \
    --enable-schannel --enable-zlib --extra-cflags=-I../zlib/ucrt64/include --extra-ldflags=-L../lib \
    --enable-protocol=file,pipe,http,https,tcp,tls,crypto \
    --enable-demuxer=aac,ac3,aiff,ape,asf,flac,ogg,wav,mov,mp3,matroska,mpegts,hls,loas,wv \
    --enable-decoder='aac*,ac3*,alac,ape,eac3,flac,mp1*,mp2*,mp3*,opus,vorbis,wavpack,wma*,pcm_*,adpcm_*,mjpeg,png,bmp,webp,gif' \
    --enable-parser=aac,aac_latm,ac3,flac,mpegaudio,opus,vorbis,mjpeg,png,webp,gif \
    --enable-filter=aresample --enable-encoder=pcm_f32le --enable-muxer=pcm_f32le,image2pipe
# 不让 FFmpeg 从外层应用仓库读取版本号。
make -j"$(nproc)" REVISION="$(cat ../src/FFmpeg-*/RELEASE)-$1" ffmpeg.exe ffprobe.exe
mkdir -p ../bin
cp ffmpeg.exe ffprobe.exe ../bin/
for dll in lib*/*-*.dll; do
    llvm-strip -o "../bin/$(basename "$dll")" "$dll"
done
