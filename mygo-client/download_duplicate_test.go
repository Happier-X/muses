package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestDownloadDuplicatePolling(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var busy *ui.Signal[bool]
		var requests []context.Context
		var shown []string
		responses := make(chan string, 1)
		read := func(ctx context.Context) (downloadDuplicate, error) {
			requests = append(requests, ctx)
			// 模拟底层读取未能立刻响应取消，稍后仍返回旧结果。
			return downloadDuplicate{ID: <-responses}, nil
		}
		tt := ui.NewTester(func() {
			busy = ui.NewSignal(false)
			pollDownloadDuplicates(busy, read, func(next downloadDuplicate) {
				shown = append(shown, next.ID)
			})
		}, 320, 200)
		defer checkAndCloseUI(t, tt)
		defer close(responses)
		step := func(d time.Duration, want int) {
			t.Helper()
			tt.Advance(d)
			synctest.Wait()
			tt.Frame()
			if len(requests) != want {
				t.Fatalf("查询次数为 %d，期望 %d", len(requests), want)
			}
		}
		finish := func(id string) {
			responses <- id
			synctest.Wait()
			tt.Frame()
		}
		step(2*time.Second, 1)
		tt.SetWindowHidden(true)
		tt.Frame()
		if requests[0].Err() == nil {
			t.Fatal("窗口隐藏后仍在查询")
		}
		tt.SetWindowHidden(false)
		tt.Frame()
		step(5*time.Second, 1)
		finish("隐藏前的旧提示")
		step(2*time.Second, 2)
		busy.Set(true)
		tt.Frame()
		if requests[1].Err() == nil {
			t.Fatal("应答时未取消先前的查询")
		}
		step(4*time.Second, 2)
		busy.Set(false)
		tt.Frame()
		finish("应答前的旧提示")
		step(2*time.Second, 3)
		finish("新提示")
		if len(shown) != 1 || shown[0] != "新提示" {
			t.Fatalf("弹窗结果异常 %v", shown)
		}
		tt.SetWindowHidden(true)
		tt.Frame()
		step(8*time.Second, 3)
	})
}

func TestDownloadDuplicatePrompt(t *testing.T) {
	var prompt downloadDuplicate
	if err := json.Unmarshal([]byte(`{"id":"abc","title":"夜曲","quality":"flac","count":7,"versions":[
		{"extension":"mp3","audioQuality":"HQ","source":"本地音源"},
		{"extension":"flac","audioQuality":"FLAC","sourceType":"WEBDAV"},
		{"extension":"bin"},{"extension":"dsf"},{"extension":"wav"},{"source":"隐藏版本"}
	]}`), &prompt); err != nil {
		t.Fatal(err)
	}
	text := prompt.description()
	for _, want := range []string{"「夜曲」", "MP3 · HQ · 本地音源", "FLAC · WebDAV", "音质未确认 · 本地曲库", "DSF · 本地曲库", "另有 2 个版本", "本次选择：FLAC 无损", "仍要继续下载吗"} {
		if !strings.Contains(text, want) {
			t.Errorf("缺少 %s，实际提示 %s", want, text)
		}
	}
	if strings.Contains(text, "FLAC · FLAC") || strings.Contains(text, "隐藏版本") {
		t.Fatal(text)
	}
	if (downloadDuplicate{ID: "1", Message: "旧版提示"}).description() != "旧版提示" || (downloadDuplicate{}).description() != "" {
		t.Fatal("旧提示或空轮询响应不兼容")
	}
}

func TestDownloadQualityOptions(t *testing.T) {
	var prefs downloadPreferences
	if err := json.Unmarshal([]byte(`{"qualityKeys":["128k","flac","flac24bit","hires","atmos","atmos_plus","master","new"],"target":"DEVICE::","targets":[{"key":"DEVICE::","label":"设备下载目录"}]}`), &prefs); err != nil {
		t.Fatal(err)
	}
	expected := []string{"128k", "无损", "24bit", "Hi-Res", "全景声", "全景声+", "母带", "new"}
	if len(prefs.Qualities) != len(expected) || len(prefs.Targets) != 1 || prefs.Targets[0].Key != prefs.Target {
		t.Fatal(prefs)
	}
	for i, want := range expected {
		if prefs.Qualities[i].Label != want {
			t.Fatal(prefs.Qualities)
		}
	}
	var task downloadTask
	if err := json.Unmarshal([]byte(`{"qualityKey":"flac","requestedQualityKey":"hires","downloadedBytes":0}`), &task); err != nil || task.Quality != "无损" || task.RequestedQuality != "Hi-Res" {
		t.Fatal(task, err)
	}
	if err := json.Unmarshal([]byte(`{"qualities":[{"key":"a","label":"旧音质"}]}`), &prefs); err != nil || len(prefs.Qualities) != 1 || prefs.Qualities[0].Label != "旧音质" {
		t.Fatal(prefs, err)
	}
}
