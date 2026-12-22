package main

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"time"
)

const (
	playbackFileMissing         = "音频文件不存在或已失效，请重新扫描音源。"
	playbackWebDAVAuth          = "WebDAV 认证失败，请检查账号或重新添加音源。"
	playbackOnlineResolveFailed = "在线音源解析失败，请检查音源脚本是否可用。"
)

func playbackSourceError(err error) string {
	var response *engineHTTPError
	if errors.As(err, &response) && response.status == http.StatusBadRequest {
		switch response.detail {
		case "曲目不存在":
			return playbackFileMissing
		case "WebDAV 缺少用户名", "WebDAV 缺少密码":
			return playbackWebDAVAuth
		case playbackOnlineResolveFailed:
			return response.detail
		}
	}
	return err.Error()
}

func localPlaybackFileError(path string) string {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist), err == nil && !info.Mode().IsRegular():
		return playbackFileMissing
	case err != nil:
		return "本地音频文件不可访问，请重新扫描或重新授权。"
	}
	return ""
}

func nextPlayableAfterFailure(queue []string, current string, failed map[string]bool) string {
	index := slices.Index(queue, current)
	for offset := 1; offset <= len(queue); offset++ {
		id := queue[(index+offset)%len(queue)]
		if id != current && !failed[id] {
			return id
		}
	}
	return ""
}

func (p *windowsPlayback) recordPlaybackAttempt(id string) {
	if p.attemptedSongs == nil {
		p.attemptedSongs = make(map[string]bool)
	}
	p.attemptedSongs[id] = true
}

func (p *windowsPlayback) allQueueSongsAttempted() bool {
	for _, id := range p.queue {
		if !p.attemptedSongs[id] {
			return false
		}
	}
	return true
}

func (p *windowsPlayback) classifyPlaybackFailure(ctx context.Context, webDav bool) (string, bool) {
	if webDav {
		request, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		var failure struct{ Status int }
		_ = call(request, "/library/playback-failure", map[string]string{"songId": p.current.SongID}, &failure)
		switch failure.Status {
		case 401, 403:
			return playbackWebDAVAuth, false
		case 429:
			return "服务器请求过于频繁，请稍后再试。", false
		}
	}
	return "播放失败，请检查音频文件或网络连接。", true
}

func (p *windowsPlayback) scanPlaybackTags(track *nativeTrack) {
	if track.sourceType != "LOCAL" && track.sourceType != "WEBDAV" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	result := make(chan *song, 1)
	track.cancelTags, track.tagResult = cancel, result
	id := p.current.SongID
	go func() {
		defer cancel()
		defer close(result)
		var response struct{ Song *song }
		if call(ctx, "/library/playback-tags", map[string]string{"songId": id}, &response) == nil {
			result <- response.Song
		}
	}()
}

func (p *windowsPlayback) collectPlaybackTags() {
	if p.native == nil || p.native.tagResult == nil {
		return
	}
	select {
	case updated := <-p.native.tagResult:
		p.native.tagResult = nil
		if updated != nil {
			p.current.Song = updated
			p.tagsRevision++
		}
	default:
	}
}
