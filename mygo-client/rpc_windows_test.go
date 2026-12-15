package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestHandshake(t *testing.T) {
	for _, raw := range []string{`{}`, `{"port":1}`, `{"port":65536,"token":"x"}`, `{"port":1234,"token":""}`, `{"port":47821,"token":null}`} {
		if _, err := handshake([]byte(raw)); err == nil {
			t.Errorf("接受了无效握手 %s", raw)
		}
	}
}

func TestEngineContract(t *testing.T) {
	for _, tc := range []struct {
		cmd        command
		path, body string
	}{
		{command{path: "/library/songs"}, "/library/songs", ""},
		{command{path: "/player/state"}, "/player/state", ""},
		{play("曲 & +"), "/player/play", `{"songId":"曲 \u0026 +"}`},
		{control("previous"), "/player/previous", "{}"},
		{control("toggle"), "/player/toggle", "{}"},
		{control("next"), "/player/next", "{}"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			e, err := handshake([]byte(`{"port":23456,"token":"test","pid":123,"version":"1"}`))
			if err != nil {
				t.Fatal(err)
			}
			c := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() != "http://127.0.0.1:23456"+tc.path || r.Header.Get("Authorization") != "Bearer test" {
					t.Fatal("地址或认证不匹配")
				}
				data, _ := io.ReadAll(r.Body)
				if strings.TrimSpace(string(data)) != tc.body {
					t.Fatalf("请求体 %s", data)
				}
				if tc.body == "" && r.Method != "GET" || tc.body != "" && (r.Method != "POST" || r.Header.Get("Content-Type") != "application/json") {
					t.Fatal("请求方法或类型错误")
				}
				raw := `{"songId":"1","isPlaying":true,"positionMs":1500,"song":{"id":"1","artist":null,"title":"歌"}}`
				if tc.path == "/library/songs" {
					raw = `{"total":1,"songs":[{"id":"1","title":"歌","album":null}]}`
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw))}, nil
			})}
			var p state
			var l library
			var out any = &p
			if tc.path == "/library/songs" {
				out = &l
			}
			if err := e.request(context.Background(), c, tc.cmd.path, tc.cmd.body, out); err != nil {
				t.Fatal(err)
			}
			if out == &l {
				if len(l.Songs) != 1 || l.Songs[0].ID != "1" {
					t.Fatal(l)
				}
			} else if !p.IsPlaying || p.SongID != "1" || p.PositionMs != 1500 || p.Song == nil || p.Song.Title != "歌" {
				t.Fatal(p)
			}
		})
	}
}

func TestDevUnauthorized(t *testing.T) {
	e, err := handshake([]byte(`{"port":47821,"token":""}`))
	if err != nil {
		t.Fatal(err)
	}
	c := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "" {
			t.Fatal("开发态不应发送认证头")
		}
		return &http.Response{StatusCode: 401, Body: io.NopCloser(strings.NewReader("unauthorized"))}, nil
	})}
	if err := e.request(context.Background(), c, "/player/state", nil, &state{}); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatal(err)
	}
}
