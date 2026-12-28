// Package transfer 负责下载音频分片，平台层只保存进度和处理入库。
package transfer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxAudio = 4 << 30

var client = &http.Client{
	Timeout: 10 * time.Minute,
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   30 * time.Second,
		ResponseHeaderTimeout: time.Minute,
		IdleConnTimeout:       90 * time.Second,
	},
}

func (j *job) download(ctx context.Context, base string, r command) error {
	root, err := os.OpenRoot(base)
	if err != nil {
		return errors.New("无法打开下载暂存目录")
	}
	defer root.Close()
	path := filepath.Join(r.Task, "audio.part")
	info, err := root.Lstat(path)
	if err == nil && !info.Mode().IsRegular() {
		return errors.New("无效的下载分片")
	}
	var offset int64
	if err == nil && r.Validator != "" && info.Size() > 0 && info.Size() <= maxAudio {
		offset = info.Size()
	}
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.URL, nil)
		if err != nil || req.URL.Host == "" || (req.URL.Scheme != "http" && req.URL.Scheme != "https") {
			return errors.New("下载地址无效")
		}
		req.Header.Set("Accept-Encoding", "identity")
		req.Header.Set("User-Agent", "lx-music")
		if offset > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
			req.Header.Set("If-Range", r.Validator)
		}
		resp, err := client.Do(req)
		if err != nil {
			return networkError(err)
		}
		// 有些音源会忽略 If-Range，不能把新版文件拼到旧分片上。
		// 只重试一次，确认新响应可写之前保留原分片。
		if offset > 0 && (resp.StatusCode == http.StatusRequestedRangeNotSatisfiable ||
			resp.StatusCode == http.StatusPartialContent && validatorChanged(resp.Header, r.Validator)) {
			resp.Body.Close()
			offset = 0
			continue
		}
		defer resp.Body.Close()
		return j.save(ctx, root, path, resp, offset, r.Validator)
	}
	return errors.New("续传位置无效")
}

func validatorChanged(headers http.Header, previous string) bool {
	name := "Last-Modified"
	if strings.HasPrefix(previous, "\"") {
		name = "ETag"
	}
	current := headers.Get(name)
	return current != "" && current != previous
}

func networkError(err error) error {
	var e net.Error
	if errors.As(err, &e) && e.Timeout() {
		return errors.New("音源响应超时")
	}
	if errors.Is(err, context.Canceled) {
		return errors.New("下载已取消")
	}
	return errors.New("音频传输中断，请重试")
}

func (j *job) save(ctx context.Context, root *os.Root, path string, resp *http.Response, offset int64, previous string) error {
	switch resp.StatusCode {
	case 403, 404, 410:
		j.mu.Lock()
		j.state.Unavailable = true
		j.mu.Unlock()
		return fmt.Errorf("下载地址不可用：HTTP %d", resp.StatusCode)
	case 200:
		offset = 0
	case 206:
	default:
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	validator := resp.Header.Get("ETag")
	if validator == "" || strings.HasPrefix(validator, "W/") {
		validator = resp.Header.Get("Last-Modified")
	}
	size := resp.ContentLength
	if resp.StatusCode == 206 {
		var start, end int64
		var total string
		n, err := fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-%d/%s", &start, &end, &total)
		if err != nil || n != 3 || start != offset || end < start || end >= maxAudio || size >= 0 && end-start+1 != size || total != "*" && total != fmt.Sprint(end+1) {
			return errors.New("音源返回的续传位置无效，请重试")
		}
		size = end - start + 1
		if offset > 0 {
			if validator == "" {
				validator = previous
			}
		}
	}
	var length *int64
	if size >= 0 {
		if size > maxAudio-offset {
			return errors.New("音频文件超过支持的大小")
		}
		total := size + offset
		length = &total
	}
	flags := os.O_CREATE | os.O_RDWR | os.O_TRUNC
	if offset > 0 {
		flags = os.O_RDWR | os.O_APPEND
	}
	f, err := root.OpenFile(path, flags, 0600)
	if err != nil {
		return errors.New("无法打开下载分片")
	}
	defer f.Close()
	if stat, err := f.Stat(); err != nil || stat.Size() != offset {
		return errors.New("下载分片已变化")
	}
	j.progress(offset, length, validator)
	buf := make([]byte, 64<<10)
	// 连接已建立但长时间没有数据时中止，正常大文件允许连续传输十分钟。
	idle := time.AfterFunc(time.Minute, func() { resp.Body.Close() })
	defer idle.Stop()
	for {
		n, readErr := resp.Body.Read(buf)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if n > 0 {
			idle.Reset(time.Minute)
			if int64(n) > maxAudio-offset {
				return errors.New("音频文件超过支持的大小")
			}
			if length != nil && int64(n) > *length-offset {
				return errors.New("音源返回的数据超过声明的分片长度")
			}
			if _, err = f.Write(buf[:n]); err != nil {
				return errors.New("写入下载分片失败，请检查剩余空间")
			}
			offset += int64(n)
			j.progress(offset, length, validator)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return networkError(readErr)
		}
	}
	if offset <= 0 || length != nil && offset != *length {
		return errors.New("音频文件未完整下载，请重试")
	}
	var header [16]byte
	n, _ := f.ReadAt(header[:], 0)
	j.mu.Lock()
	j.state.Extension = extension(header[:n])
	j.mu.Unlock()
	if err = f.Sync(); err != nil {
		return errors.New("保存下载分片失败")
	}
	return nil
}

func extension(header []byte) string {
	magic := string(header)
	switch {
	case strings.HasPrefix(magic, "fLaC"):
		return "flac"
	case strings.HasPrefix(magic, "ID3"):
		return "mp3"
	case strings.HasPrefix(magic, "OggS"):
		return "ogg"
	case len(magic) >= 12 && magic[:4] == "RIFF" && magic[8:12] == "WAVE":
		return "wav"
	case len(magic) >= 8 && magic[4:8] == "ftyp":
		return "m4a"
	case len(header) >= 2 && header[0] == 0xff && header[1]&0xe0 == 0xe0:
		if header[1]&0xf6 == 0xf0 {
			return "aac"
		}
		return "mp3"
	}
	return ""
}
