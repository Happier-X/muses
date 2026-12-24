package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestAIBase(t *testing.T) {
	for _, bad := range []string{"", "https://", "https:///v1", "..https://example.com", "ftp://example.com", "example.com", "https://api.deep seek.com", "https://example.com/?token", "https://example.com/#part", "https://name:pw@example.com"} {
		if _, err := aiBase(bad); err == nil {
			t.Errorf("接受了无效地址 %q", bad)
		}
	}
	for input, want := range map[string]string{" \ufeffhttps://\r\nexample.com/\tv1\u200b/ \n": "https://example.com/v1", "http://localhost:11434/v1/": "http://localhost:11434/v1", "https://host/proxy/v1": "https://host/proxy/v1"} {
		if got, err := aiBase(input); err != nil || got != want {
			t.Fatal(got, err)
		}
	}
}

func TestAITransport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer mock-key" {
			t.Error("密钥未放在授权头中")
		}
		switch r.URL.Path {
		case "/v1/models":
			if r.Method != "GET" {
				t.Error(r.Method)
			}
			fmt.Fprint(w, `{"data":[{"id":" one "},{"id":""},{"id":"two"},{"id":"one"}]}`)
		case "/v1/chat/completions":
			raw, _ := io.ReadAll(r.Body)
			var body struct {
				Model       string
				Temperature float64
				Stream      bool
				Messages    []struct{ Role, Content string }
			}
			if r.Method != "POST" || strings.Contains(string(raw), "mock-key") || json.Unmarshal(raw, &body) != nil || body.Model != "model" || body.Temperature != 0.1 || body.Stream || len(body.Messages) != 2 || body.Messages[0].Content != scrapeSystem || body.Messages[1].Content != "候选" {
				t.Error("模型请求不符合约定")
			}
			fmt.Fprint(w, `{"choices":[{"message":{"content":"判断"}}]}`)
		case "/jump/models":
			http.Redirect(w, r, "/leak", 302)
		case "/bad/models":
			http.Error(w, "mock-key", 401)
		case "/empty/models":
			fmt.Fprint(w, "{}")
		default:
			t.Errorf("意外请求 %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	base := srv.URL + "/v1/\n"
	models, err := aiModels(t.Context(), base, "mock-key")
	if err != nil || !reflect.DeepEqual(models, []string{"one", "two"}) {
		t.Fatal(models, err)
	}
	cfg := recommendationConfig{BaseURL: base, Model: " model ", APIKey: "mock-key"}
	content, err := aiComplete(t.Context(), cfg, scrapeSystem, "候选", 0.1)
	if err != nil || content != "判断" {
		t.Fatal(content, err)
	}
	for _, p := range []string{"/jump", "/bad", "/empty"} {
		if _, err := aiModels(t.Context(), srv.URL+p, "mock-key"); err == nil || strings.Contains(err.Error(), "mock-key") {
			t.Errorf("错误处理失败 %v", err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := aiModels(ctx, base, "mock-key"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestAIScrapeCandidates(t *testing.T) {
	var in matchInput
	if err := json.Unmarshal([]byte(`{"seq":88,"original":{"title":"原曲","path":"private-path"},"textCandidates":[{"title":"作品","recordingId":"录音","releaseId":"发行","durationSec":123,"url":"private-url"},{}],"lyricsCandidates":[{"excerpt":"歌词"}]}`), &in); err != nil {
		t.Fatal(err)
	}
	for len(in.Text) < 13 {
		in.Text = append(in.Text, in.Text[0])
	}
	prompt, err := in.prompt()
	if err != nil || strings.Contains(prompt, "private") || strings.Contains(prompt, "seq") || strings.Contains(prompt, "text-12") {
		t.Fatal(prompt, err)
	}
	for _, expected := range []string{"原曲", "录音", "发行", "123", "text-11", "lyrics-0"} {
		if !strings.Contains(prompt, expected) {
			t.Error(expected)
		}
	}
	good := `{"text":{"confidence":"high","candidateId":"text-0","reason":"相同"},"lyrics":{"confidence":"high","candidateId":"lyrics-0","reason":"匹配"}}`
	choice, err := in.parse("```json\n" + good + "\n```")
	if err != nil || choice.TextIndex == nil || *choice.TextIndex != 0 || choice.LyricsIndex == nil || *choice.LyricsIndex != 0 {
		t.Fatal(choice, err)
	}
	for _, id := range []string{`"text--1"`, `"text-1"`, `"lyrics-0"`, `"text-12"`, `"text-00"`, "0", "null", "[]"} {
		choice, err := in.parse(strings.Replace(good, `"text-0"`, id, 1))
		if err != nil || choice.TextIndex != nil || choice.LyricsIndex == nil {
			t.Error(id, choice, err)
		}
	}
	for _, s := range []string{strings.Replace(good, "high", "uncertain", 1), strings.Replace(good, "相同", " ", 1), `{"text":{"candidateId":"text-0","reason":"缺少置信判断"}}`} {
		choice, err := in.parse(s)
		if err != nil || choice.TextIndex != nil {
			t.Error(choice, err)
		}
	}
	for _, s := range []string{"invalid", "{}", "null"} {
		if _, err := in.parse(s); err == nil {
			t.Error(s)
		}
	}
	empty, err := (matchInput{}).parse(good)
	if err != nil || empty.TextIndex != nil || empty.LyricsIndex != nil {
		t.Error(empty, err)
	}
}
