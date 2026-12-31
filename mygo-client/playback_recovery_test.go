package main

import (
	"encoding/json"
	"testing"

	"muses/mygo-client/internal/contract"
)

func TestMediaRecoveryOrder(t *testing.T) {
	for _, tc := range []struct {
		order *[]int32
		next  int32
	}{{nil, 2}, {new([]int32{2, 1, 0}), 0}} {
		var r mediaRecovery
		data, err := json.Marshal(contract.RecoveryInput{Indices: tc.order, Queue: []string{"甲", "乙", "丙"}, Current: new("乙"), Index: 1})
		if err != nil {
			t.Fatal(err)
		}
		var got contract.RecoveryDecision
		if err := json.Unmarshal(r.reply(data), &got); err != nil || got.Stop || got.Next != tc.next {
			t.Fatal(err, got)
		}
	}
}

func TestMediaRecoveryQueue(t *testing.T) {
	var r mediaRecovery
	q := []string{"乙", "甲", "丙", "甲"}
	for _, tc := range []struct {
		current     string
		index, next int
	}{
		{"丙", 2, 3}, {"甲", 3, 0}, {"乙", 0, -1},
	} {
		d := r.decide(mediaFailure{Queue: q, Current: tc.current, Index: tc.index})
		if d.Next != tc.next || d.Stop {
			t.Fatalf("%+v: %+v", tc, d)
		}
	}
	r.reset()
	if got := r.decide(mediaFailure{Queue: q, Index: 88, Current: "失效"}); got.Next != 0 {
		t.Fatal(got)
	}
	if got := r.decide(mediaFailure{Index: -1}); got.Next != -1 {
		t.Fatal(got)
	}
	if got := r.decide(mediaFailure{Queue: []string{"甲", "甲"}, Current: "甲"}); got.Next != -1 {
		t.Fatal(got)
	}
}

func TestMediaRecoveryStopsServerFailures(t *testing.T) {
	var r mediaRecovery
	for _, code := range []int{429, 500, 502, 599} {
		f := mediaFailure{HTTP: code, Current: "a", Index: 0, Queue: []string{"a", "b"}}
		b, err := json.Marshal(f)
		if err != nil {
			t.Fatal(err)
		}
		var got recoveryDecision
		if err := json.Unmarshal(r.reply(b), &got); err != nil {
			t.Fatal(err)
		}
		if !got.Stop || got.Next != -1 || len(r.attempted) != 0 {
			t.Fatalf("%d: %+v", code, got)
		}
	}
	var invalid recoveryDecision
	if err := json.Unmarshal(r.reply([]byte("{")), &invalid); err != nil || !invalid.Stop || invalid.Next != -1 {
		t.Fatal(invalid, err)
	}
}

func TestMediaFailureMessages(t *testing.T) {
	const bad = "ERROR_CODE_IO_BAD_HTTP_STATUS"
	const expired = "ERROR_CODE_AUTHENTICATION_EXPIRED"
	for _, tc := range []struct {
		code, source string
		http         int
		want         string
	}{
		{bad, "", 0, "播放请求失败，请检查音源或稍后重试。"},
		{expired, "", 0, "播放请求失败，请检查音源或稍后重试。"},
		{expired, "WEBDAV", 0, playbackWebDAVAuth},
		{bad, "WEBDAV", 403, playbackWebDAVAuth},
		{bad, "ONLINE", 401, "在线音源拒绝播放请求，请重试或更换音源脚本。"},
		{bad, "ONLINE", 403, "在线音源拒绝播放请求，请重试或更换音源脚本。"},
		{bad, "", 403, "播放服务器拒绝访问，请检查音源或稍后重试。"},
		{bad, "WEBDAV", 404, "音频文件不存在或播放链接已失效，请重试。"},
		{bad, "ONLINE", 410, "在线音源播放链接已失效，请重试或更换音源脚本。"},
		{bad, "WEBDAV", 429, "触发限流，稍后重试"},
		{bad, "WEBDAV", 503, playbackUnavailable},
		{"ERROR_CODE_IO_FILE_NOT_FOUND", "", 0, playbackFileMissing},
		{"ERROR_CODE_IO_NETWORK_CONNECTION_FAILED", "", 0, playbackNetworkFailure},
		{"ERROR_CODE_IO_NETWORK_CONNECTION_TIMEOUT", "", 0, playbackNetworkFailure},
		{"ERROR_CODE_IO_UNSPECIFIED", "", 0, playbackNetworkFailure},
		{"ERROR_CODE_IO_NO_PERMISSION", "", 0, "本地音频文件不可访问，请重新扫描或重新授权。"},
		{"ERROR_CODE_DRM_CONTENT_ERROR", "", 0, "本地音频文件不可访问，请重新扫描或重新授权。"},
		{"内部路径和凭据", "", 0, playbackUnknownFailure},
	} {
		f := mediaFailure{Code: tc.code, Source: tc.source, HTTP: tc.http}
		if got := f.message(); got != tc.want {
			t.Errorf("%+v: %q", tc, got)
		}
	}
}
