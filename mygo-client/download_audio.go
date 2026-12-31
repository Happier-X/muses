package main

import (
	"context"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"

	"muses/mygo-client/internal/contract"
)

// 下载校验与 WebDAV 同名文件比较共用探测器。没有可靠参数时继续由宿主读取。
func inspectMobileDownload(ctx context.Context, id, name string) (*contract.DownloadInspection, error) {
	return inspectDownloadHeader(ctx, id, name, true)
}

// 只识别未压缩的标准 PCM。跳过封面和备注块，长度、对齐或采样参数不可信时交给平台。
func inspectWave(f io.ReaderAt, size int64) *contract.DownloadInspection {
	le := binary.LittleEndian
	var rate, frame, bits int64
	var header [16]byte
	offset := int64(12)
	for range 128 {
		if offset+8 > size {
			return nil
		}
		if _, err := f.ReadAt(header[:8], offset); err != nil {
			return nil
		}
		length := int64(le.Uint32(header[4:]))
		offset += 8
		if offset+length > size {
			return nil
		}
		switch string(header[:4]) {
		case "fmt ":
			if length < 16 || rate != 0 {
				return nil
			}
			if _, err := f.ReadAt(header[:], offset); err != nil || le.Uint16(header[:]) != 1 {
				return nil
			}
			channels := int64(le.Uint16(header[2:]))
			rate = int64(le.Uint32(header[4:]))
			frame = int64(le.Uint16(header[12:]))
			bits = int64(le.Uint16(header[14:]))
			if rate <= 0 || rate > 768000 || channels < 1 || channels > 32 || bits < 8 || bits > 32 || bits%8 != 0 || frame != channels*bits/8 || rate*frame != int64(le.Uint32(header[8:])) {
				return nil
			}
		case "data":
			if frame == 0 || length%frame != 0 {
				return nil
			}
			ms := length / frame * 1000 / rate
			if ms <= 0 {
				return nil
			}
			return &contract.DownloadInspection{DurationMs: &ms, Quality: &contract.DownloadAudioQuality{Codec: "wav", Lossless: true, SampleRate: int32(rate), BitDepth: int32(bits)}}
		}
		offset += length + length%2
	}
	return nil
}

func inspectDownloadHeader(ctx context.Context, id, name string, mp3 bool) (*contract.DownloadInspection, error) {
	if !filepath.IsLocal(name) || filepath.Base(name) != name {
		return nil, os.ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := openDownloadFolder(id)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	info, err := dir.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return nil, os.ErrInvalid
	}
	if info.Size() == 0 {
		return nil, nil
	}
	f, err := dir.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// FLAC 的 STREAMINFO 已含时长、位深与采样率，无需读取封面或解析标签。
	var header [42]byte
	if _, err := io.ReadFull(f, header[:]); err == nil && string(header[:4]) == "fLaC" {
		if ms := audioHeaderDuration(header[:]); ms > 0 && info.Size() > int64(len(header)) {
			v := binary.BigEndian.Uint64(header[18:])
			q := contract.DownloadAudioQuality{Codec: "flac", Lossless: true, SampleRate: int32(v >> 44), BitDepth: int32(v>>36&31) + 1}
			if q.BitDepth >= 4 && q.SampleRate <= 655350 {
				return &contract.DownloadInspection{DurationMs: &ms, Quality: &q}, nil
			}
		}
	}
	if string(header[:4]) == "RIFF" && string(header[8:12]) == "WAVE" && int64(binary.LittleEndian.Uint32(header[4:]))+8 == info.Size() {
		return inspectWave(f, info.Size()), nil
	}
	if mp3 {
		// 只读标签长度及首帧索引，没有声明帧数时仍由平台探测。
		var offset int64
		if string(header[:3]) == "ID3" {
			size := id3Size(header[6:10])
			if size < 0 || size > maxLocalHeader || header[5]&16 != 0 {
				return nil, nil
			}
			offset = int64(size + 10)
		}
		var frame [128]byte
		if _, err := f.ReadAt(frame[:], offset); err == nil && frame[0] == 255 && frame[1]&0xe6 == 0xe2 {
			ms := audioHeaderDuration(frame[:])
			if ms > 0 && info.Size() <= 4<<30 {
				kbps := (info.Size() - offset) * 8 / ms
				if kbps > 0 && kbps <= 640 {
					return &contract.DownloadInspection{DurationMs: &ms, Quality: &contract.DownloadAudioQuality{Codec: "mp3", Bitrate: kbps}}, nil
				}
			}
		}
	}
	return nil, nil
}
