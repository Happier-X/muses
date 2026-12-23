package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type scanTarget struct {
	ID, Root, Name, Cache string
	Fresh                 bool
	Known                 []string
}
type scannedFile struct {
	Path       string `json:"path"`
	Title      string `json:"title,omitempty"`
	Artist     string `json:"artist,omitempty"`
	Album      string `json:"album,omitempty"`
	Lyrics     string `json:"lyrics,omitempty"`
	DurationMS int64  `json:"durationMs,omitempty"`
	Quality    string `json:"quality,omitempty"`
	Tagged     bool   `json:"tagged,omitempty"`
	Cover      bool   `json:"cover,omitempty"`
}

type localProgress struct {
	id    string
	value scanProgress
}

var activeLocalScan atomic.Pointer[localProgress]
var localScanLock sync.Mutex

func readScanProgress(ctx context.Context, source musicSource, out *scanProgress) error {
	if source.Type != "LOCAL" {
		return remoteScanProgress(ctx, source, out)
	}
	if current := activeLocalScan.Load(); current != nil && current.id == source.ID {
		*out = current.value
	}
	return nil
}

func scanLocalSource(ctx context.Context, body map[string]string) (sourceScanResult, error) {
	var result sourceScanResult
	if !localScanLock.TryLock() {
		return result, errors.New("正在扫描其他音乐文件夹，请稍后重试")
	}
	defer localScanLock.Unlock()
	defer activeLocalScan.Store(nil)
	target, err := prepareLocal(ctx, body["id"], body["path"])
	if err != nil {
		return result, err
	}
	if target.ID == "" || !filepath.IsAbs(target.Root) || !filepath.IsAbs(target.Cache) || target.Known == nil {
		return result, errors.New("音源目录信息不完整")
	}
	tracks, err := collectLocal(ctx, target, func(p scanProgress) { activeLocalScan.Store(&localProgress{target.ID, p}) })
	if err != nil {
		return result, err
	}
	if err = ctx.Err(); err != nil {
		return result, err
	}
	single := body["id"] != "" && body["batch"] != "true"
	result, err = commitLocal(ctx, target.ID, target.Root, target.Fresh, tracks)
	if err != nil {
		return result, err
	}
	if single {
		if err = call(ctx, "/library/enqueue-untagged", map[string]any{}, &struct{}{}); err != nil {
			return result, err
		}
	}
	switch {
	case result.Skipped:
		result.Message = fmt.Sprintf("%s · 扫描仅发现 %d 首，已保留原曲库", target.Name, result.Scanned)
	case result.Scanned == 0:
		result.Message = target.Name + " · 未发现支持的音频文件"
	default:
		result.Message = fmt.Sprintf("%s · 找到 %d 首，新增 %d 首", target.Name, result.Scanned, result.Added)
		if result.Missing > 0 {
			result.Message += fmt.Sprintf("，%d 首未找到", result.Missing)
		}
	}
	return result, nil
}

func supportedAudio(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".aac", ".aiff", ".alac", ".ape", ".flac", ".m4a", ".m4b", ".mp3", ".ogg", ".opus", ".wav", ".wma":
		return true
	}
	return false
}

func collectLocal(ctx context.Context, target scanTarget, progress func(scanProgress)) ([]scannedFile, error) {
	known := make(map[string]bool, len(target.Known))
	for _, path := range target.Known {
		known[strings.ToLower(filepath.Clean(path))] = true
	}
	tracks := make([]scannedFile, 0, len(known))
	var pending []int
	err := filepath.WalkDir(target.Root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == target.Root && !entry.IsDir() {
			return errors.New("音乐文件夹不可用")
		}
		if entry.IsDir() || !entry.Type().IsRegular() || !supportedAudio(path) {
			return nil
		}
		if !known[strings.ToLower(path)] {
			pending = append(pending, len(tracks))
		}
		tracks = append(tracks, scannedFile{Path: path})
		progress(scanProgress{Current: len(tracks), File: entry.Name()})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(pending) == 0 {
		return tracks, nil
	}
	probe, err := decoderTool("ffprobe.exe")
	if err != nil {
		return nil, errors.New("找不到 ffprobe，请安装完整的解码组件")
	}
	decoder, _ := decoderTool("ffmpeg.exe")
	// 限制同时运行的探测进程，结果按目录遍历顺序写回。
	var group sync.WaitGroup
	var next, done atomic.Int64
	for range min(3, len(pending)) {
		group.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= len(pending) {
					return
				}
				track := &tracks[pending[i]]
				readLocalTags(ctx, probe, decoder, target, track)
				progress(scanProgress{Current: len(tracks) - len(pending) + int(done.Add(1)), Total: len(tracks), File: filepath.Base(track.Path)})
			}
		})
	}
	group.Wait()
	return tracks, ctx.Err()
}

func decoderTool(name string) (string, error) {
	app, err := os.Executable()
	if err != nil {
		return "", err
	}
	path := filepath.Join(filepath.Dir(app), "decoder", name)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return exec.LookPath(name)
	} else {
		return path, err
	}
}

func scanOutput(ctx context.Context, binary string, limit int64, args ...string) ([]byte, error) {
	request, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(request, binary, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(pipe, limit+1))
	if readErr != nil || int64(len(data)) > limit {
		cancel()
		_ = cmd.Wait()
		return nil, errors.New("音频标签读取失败或超出大小限制")
	}
	return data, cmd.Wait()
}

type probeStream struct {
	CodecName   string `json:"codec_name"`
	CodecType   string `json:"codec_type"`
	BitRate     string `json:"bit_rate"`
	SampleRate  string `json:"sample_rate"`
	Bits        int    `json:"bits_per_sample"`
	RawBits     string `json:"bits_per_raw_sample"`
	Duration    string
	Tags        map[string]string
	Disposition struct {
		Attached int `json:"attached_pic"`
	}
}

func (stream probeStream) quality() string {
	rate, _ := strconv.Atoi(stream.SampleRate)
	bits, _ := strconv.Atoi(stream.RawBits)
	bitrate, _ := strconv.Atoi(stream.BitRate)
	switch stream.CodecName {
	case "flac", "alac", "ape", "wmalossless":
	default:
		if !strings.HasPrefix(stream.CodecName, "pcm_") {
			if bitrate >= 256000 {
				return "HQ"
			}
			if bitrate > 0 {
				return "标准"
			}
			return ""
		}
	}
	if max(stream.Bits, bits) > 16 || rate > 48000 {
		return "Hi-Res"
	}
	return "SQ"
}

func readLocalTags(ctx context.Context, probe, decoder string, target scanTarget, track *scannedFile) {
	const fields = "format=duration:format_tags:stream=codec_name,codec_type,bit_rate,sample_rate,bits_per_sample,bits_per_raw_sample,duration:stream_tags:stream_disposition=attached_pic"
	data, err := scanOutput(ctx, probe, 2<<20, "-v", "error", "-protocol_whitelist", "file", "-show_entries", fields, "-of", "json", "-i", track.Path)
	if err != nil {
		return
	}
	var metadata struct {
		Format struct {
			Duration string
			Tags     map[string]string
		}
		Streams []probeStream
	}
	if json.Unmarshal(data, &metadata) != nil {
		return
	}
	var audio *probeStream
	cover := -1
	for i, s := range metadata.Streams {
		if audio == nil && s.CodecType == "audio" {
			audio = &metadata.Streams[i]
		}
		if cover < 0 && s.CodecType == "video" && s.Disposition.Attached == 1 {
			cover = i
		}
	}
	if audio == nil {
		return
	}
	track.Tagged = true
	track.Quality = audio.quality()
	for _, duration := range []string{metadata.Format.Duration, audio.Duration} {
		if seconds, err := strconv.ParseFloat(duration, 64); err == nil && seconds > 0 && seconds < 9e15 {
			track.DurationMS = int64(seconds*1000 + 0.5)
			break
		}
	}
	for _, tags := range []map[string]string{audio.Tags, metadata.Format.Tags} {
		for key, value := range tags {
			if strings.TrimSpace(value) == "" {
				continue
			}
			key = strings.ToLower(key)
			switch key {
			case "title":
				track.Title = value
			case "artist":
				track.Artist = value
			case "album":
				track.Album = value
			case "lyrics", "unsyncedlyrics", "unsynced lyrics":
				track.Lyrics = value
			default:
				if strings.HasPrefix(key, "lyrics-") && track.Lyrics == "" {
					track.Lyrics = value
				}
			}
		}
	}
	if cover < 0 || decoder == "" {
		return
	}
	image, err := scanOutput(ctx, decoder, 8<<20, "-nostdin", "-v", "error", "-protocol_whitelist", "file", "-i", track.Path, "-map", fmt.Sprintf("0:%d", cover), "-frames:v", "1", "-c:v", "copy", "-f", "image2pipe", "pipe:1")
	if err != nil || len(image) == 0 {
		return
	}
	id := fmt.Sprintf("%x", sha256.Sum256([]byte(target.ID+"|"+track.Path)))
	if os.MkdirAll(target.Cache, 0700) != nil {
		return
	}
	tmp, err := os.CreateTemp(target.Cache, "cover-*.tmp")
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(image)
	closeErr := tmp.Close()
	track.Cover = err == nil && closeErr == nil && os.Rename(tmp.Name(), filepath.Join(target.Cache, id)) == nil
}
