package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"muses/mygo-client/internal/contract"
)

var downloadTaskFolder = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")

func openDownloadFolder(id string) (*os.Root, error) {
	if !downloadTaskFolder.MatchString(id) || !filepath.IsLocal(id) {
		return nil, os.ErrInvalid
	}
	base, err := os.OpenRoot(transferDirectory())
	if err != nil {
		return nil, err
	}
	defer base.Close()
	info, err := base.Lstat(id)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, os.ErrInvalid
	}
	return base.OpenRoot(id)
}

func inspectDownloadFile(ctx context.Context, id, name string) (*contract.DownloadInspection, error) {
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
	probe, err := decoderTool("ffprobe.exe")
	if err != nil {
		return nil, nil
	}
	// 只允许本地音频容器。下载分片没有媒体扩展名，由探测器按内容识别。
	data, err := scanOutput(ctx, probe, 64<<10, "-v", "error", "-protocol_whitelist", "file", "-format_whitelist", "mp3,flac,wav,ogg,aac,mov,mp4,m4a,3gp,3g2,mj2,asf,ape,aiff", "-select_streams", "a:0", "-show_entries", "format=duration,bit_rate:stream=codec_name,sample_rate,bits_per_sample,bits_per_raw_sample,bit_rate,duration", "-of", "json", "-i", filepath.Join(dir.Name(), name))
	if err != nil {
		return nil, ctx.Err()
	}
	var result struct {
		Format  probeStream
		Streams []probeStream
	}
	if json.Unmarshal(data, &result) != nil || len(result.Streams) == 0 {
		return nil, nil
	}
	stream := result.Streams[0]
	if stream.BitRate == "" {
		stream.BitRate = result.Format.BitRate
	}
	m := stream.measurement()
	if m.Lossless && (m.Bits <= 0 || m.SampleRate <= 0) || !m.Lossless && m.BitrateKbps <= 0 {
		return nil, nil
	}
	for _, value := range []string{stream.Duration, result.Format.Duration} {
		if sec, err := strconv.ParseFloat(value, 64); err == nil && sec > 0 && sec < 9e15 {
			ms := int64(sec*1000 + 0.5)
			q := contract.DownloadAudioQuality{Codec: stream.CodecName, Lossless: m.Lossless, BitDepth: int32(m.Bits), SampleRate: int32(m.SampleRate), Bitrate: int64(m.BitrateKbps)}
			return &contract.DownloadInspection{DurationMs: &ms, Quality: &q}, nil
		}
	}
	return nil, nil
}

// 只操作当前任务的两个固定文件。候选保存失败时保留原备用文件和下载分片。
func manageDownloadBackup(ctx context.Context, id, event string) bool {
	const part, backup = "audio.part", "audio.fallback"
	if ctx.Err() != nil {
		return false
	}
	dir, err := openDownloadFolder(id)
	if err != nil {
		return false
	}
	defer dir.Close()
	switch event {
	case "clear":
		err = dir.Remove(backup)
		return err == nil || errors.Is(err, os.ErrNotExist)
	case "restore":
		info, err := dir.Lstat(backup)
		return err == nil && info.Mode().IsRegular() && info.Size() > 0 && ctx.Err() == nil && dir.Rename(backup, part) == nil
	case "save":
		info, err := dir.Lstat(part)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return false
		}
		src, err := dir.Open(part)
		if err != nil {
			return false
		}
		defer src.Close()
		name := ".fallback-" + rand.Text() + ".tmp"
		dst, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return false
		}
		defer dir.Remove(name)
		for left := info.Size(); left > 0 && ctx.Err() == nil; {
			n, e := io.CopyN(dst, src, min(left, 1<<20))
			if e != nil {
				err = e
				break
			}
			left -= n
		}
		if err == nil && ctx.Err() == nil {
			err = dst.Sync()
		}
		closeErr := dst.Close()
		after, e := src.Stat()
		if err != nil || closeErr != nil || e != nil || !os.SameFile(info, after) || info.Size() != after.Size() || !info.ModTime().Equal(after.ModTime()) {
			return false
		}
		return ctx.Err() == nil && dir.Rename(name, backup) == nil
	}
	return false
}
