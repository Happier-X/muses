package main

import (
	"encoding/json"
	"muses/mygo-client/internal/contract"
	mediaplan "muses/mygo-client/internal/metadata"
	"slices"
	"sync"
)

const (
	playbackFileMissing    = "音频文件不存在或已失效，请重新扫描音源。"
	playbackWebDAVAuth     = "WebDAV 认证失败，请检查账号或重新添加音源。"
	playbackNetworkFailure = "播放失败，请检查音频文件或网络连接。"
	playbackUnavailable    = "播放服务器暂时不可用，请稍后重试。"
	playbackUnknownFailure = "播放失败，请稍后重试。"
)

// 使用播放器提供的实际顺序，至多回绕一次。重复的媒体 ID 只尝试一次。
func recoveryIndex(queue []string, index int, current string, failed map[string]bool) int {
	if index < 0 || index >= len(queue) {
		index = -1
	}
	for offset := 1; offset <= len(queue); offset++ {
		pos := (index + offset) % len(queue)
		id := queue[pos]
		if id != "" && id != current && !failed[id] {
			return pos
		}
	}
	return -1
}

func nextPlayableAfterFailure(queue []string, current string, failed map[string]bool) string {
	if i := recoveryIndex(queue, slices.Index(queue, current), current, failed); i >= 0 {
		return queue[i]
	}
	return ""
}

type mediaFailure struct {
	Code, Source, Current string
	HTTP, Index           int
	Queue                 []string
}

type recoveryDecision struct {
	Message string
	Stop    bool
	Next    int
}

// 只接收固定的错误类别，不把异常内容、路径或带签名的地址传给界面。
func (f mediaFailure) message() string {
	switch {
	case f.HTTP == 429:
		return "触发限流，稍后重试"
	case f.HTTP >= 500 && f.HTTP <= 599:
		return playbackUnavailable
	}
	switch f.Code {
	case "ERROR_CODE_IO_BAD_HTTP_STATUS", "ERROR_CODE_AUTHENTICATION_EXPIRED":
		denied := f.HTTP == 401 || f.HTTP == 403
		missing := f.HTTP == 404 || f.HTTP == 410
		switch {
		case f.Source == "WEBDAV" && (denied || f.Code == "ERROR_CODE_AUTHENTICATION_EXPIRED"):
			return playbackWebDAVAuth
		case f.Source == "ONLINE" && denied:
			return "在线音源拒绝播放请求，请重试或更换音源脚本。"
		case f.Source == "ONLINE" && missing:
			return "在线音源播放链接已失效，请重试或更换音源脚本。"
		case denied:
			return "播放服务器拒绝访问，请检查音源或稍后重试。"
		case missing:
			return "音频文件不存在或播放链接已失效，请重试。"
		default:
			return "播放请求失败，请检查音源或稍后重试。"
		}
	case "ERROR_CODE_IO_FILE_NOT_FOUND":
		return playbackFileMissing
	case "ERROR_CODE_IO_NO_PERMISSION", "ERROR_CODE_DRM_CONTENT_ERROR":
		return "本地音频文件不可访问，请重新扫描或重新授权。"
	case "ERROR_CODE_IO_NETWORK_CONNECTION_FAILED", "ERROR_CODE_IO_NETWORK_CONNECTION_TIMEOUT", "ERROR_CODE_IO_UNSPECIFIED":
		return playbackNetworkFailure
	}
	return playbackUnknownFailure
}

type mediaRecovery struct {
	mu        sync.Mutex
	attempted map[string]bool
}

func (r *mediaRecovery) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.attempted = nil
}

func (r *mediaRecovery) decide(f mediaFailure) recoveryDecision {
	result := recoveryDecision{Message: f.message(), Next: -1, Stop: f.HTTP == 429 || f.HTTP >= 500 && f.HTTP <= 599}
	if result.Stop {
		return result
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.attempted == nil {
		r.attempted = map[string]bool{}
	}
	if f.Current != "" {
		r.attempted[f.Current] = true
	}
	result.Next = recoveryIndex(f.Queue, f.Index, f.Current, r.attempted)
	if result.Next >= 0 {
		r.attempted[f.Queue[result.Next]] = true
	}
	return result
}

func (r *mediaRecovery) reply(data []byte) []byte {
	var in struct {
		mediaFailure
		ErrorCode        int
		Title, URI, Host *string
		Indices          []int
	}
	result := recoveryDecision{Message: playbackUnknownFailure, Stop: true, Next: -1}
	if json.Unmarshal(data, &in) == nil && (in.Indices == nil || len(in.Indices) == len(in.Queue)) {
		if in.Indices != nil {
			in.Index = slices.Index(in.Indices, in.Index)
		}
		result = r.decide(in.mediaFailure)
		if result.Next >= 0 && in.Indices != nil {
			result.Next = in.Indices[result.Next]
		}
	}
	report := mediaplan.PlaybackReport(result.Message, in.ErrorCode, in.Source, in.HTTP, in.Title, in.URI, in.Host)
	response := contract.RecoveryDecision{Report: report, Message: result.Message, Next: int32(result.Next), Stop: result.Stop}
	if result.Next < 0 {
		response.Visible = &result.Message
	}
	out, _ := json.Marshal(response)
	return out
}
