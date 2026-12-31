package main

import (
	"context"
	"encoding/json"
	"path/filepath"

	"muses/mygo-client/internal/contract"
	meta "muses/mygo-client/internal/metadata"
)

type truncatedDownloadError struct{ reason string }

func (e *truncatedDownloadError) Error() string { return e.reason }

// 新下载和缓存重试共用同一检查，拒绝截短音频后不写标签、不导出也不上传。
func inspectTaskAudio(ctx context.Context, task *contract.DownloadTask, name string) (*contract.DownloadInspection, error) {
	inspection, err := inspectDownloadFile(ctx, task.Id, name)
	if err != nil || inspection == nil || inspection.DurationMs == nil {
		return inspection, err
	}
	if reason := meta.DownloadDurationFailure(*inspection.DurationMs, task.Track.DurationMs, task.Track.Reference); reason != "" {
		return nil, &truncatedDownloadError{reason}
	}
	return inspection, nil
}

func inspectDownloadFile(ctx context.Context, id, name string) (*contract.DownloadInspection, error) {
	if v, err := inspectDownloadHeader(ctx, id, name, false); v != nil || err != nil {
		return v, err
	}
	dir, err := openDownloadFolder(id)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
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
	return downloadInspection(stream, result.Format.Duration), nil
}

func downloadInspection(stream probeStream, formatDuration string) *contract.DownloadInspection {
	ms, ok := probeDuration(stream.Duration, formatDuration)
	if !ok {
		return nil
	}
	m := stream.measurement()
	// 缺失码率或采样参数只影响音质判断，仍可用时长识别试听片段。
	if m.Lossless && (m.Bits <= 0 || m.SampleRate <= 0) || !m.Lossless && m.BitrateKbps <= 0 {
		return &contract.DownloadInspection{DurationMs: &ms}
	}
	q := contract.DownloadAudioQuality{Codec: stream.CodecName, Lossless: m.Lossless, BitDepth: int32(m.Bits), SampleRate: int32(m.SampleRate), Bitrate: int64(m.BitrateKbps)}
	return &contract.DownloadInspection{DurationMs: &ms, Quality: &q}
}
