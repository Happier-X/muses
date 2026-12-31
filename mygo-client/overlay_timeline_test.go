package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func BenchmarkNotificationSnapshot(b *testing.B) {
	const row = `{"timeMs":1250,"text":"测试","translation":"译文","syllables":[{"text":"测","startTimeMs":1250,"endTimeMs":1400},{"text":"试","startTimeMs":1400,"endTimeMs":1800}]}`
	data := []byte(`{"document":{"lines":[` + strings.Repeat(row+",", 511) + row + `]}}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		doc, err := decodeNotificationSnapshot(data)
		if err != nil || len(doc) != 512 || doc[511].Text != "测试" {
			b.Fatal("通知快照解析失败", err)
		}
	}
}

func TestOverlaySnapshotTiming(t *testing.T) {
	doc, err := decodeOverlaySnapshot([]byte(`{
		"songId":"新歌","artist":"歌手","title":"标题","document":{"lines":[
			{"timeMs":1250,"text":"甲","translation":"译文","syllables":[{"text":"甲","startTimeMs":1250,"endTimeMs":1400}]},
			{"timeMs":2400,"text":"乙","timingKind":"LineSynchronized","syllables":[{"text":"乙"}]},
			{"timeMs":3000,"text":"丙","timingKind":"Precise","syllables":[{"text":"丙","ruby":[{"text":"注音"}]}]}
		]}}`))
	if err != nil || doc.SongID != "新歌" || doc.Title != "标题" || doc.Artist != "歌手" || len(doc.Lines) != 3 {
		t.Fatal(doc, err)
	}
	first := doc.Lines[0]
	if first.Translation != "译文" || len(first.Syllables) != 1 || first.Syllables[0].EndTimeMS != 1400 {
		t.Fatal("默认逐字时间或翻译丢失", first)
	}
	if len(doc.Lines[1].Syllables) != 0 || doc.Lines[2].Syllables[0].Ruby[0].Text != "注音" {
		t.Fatal("行级推算与真实逐字时间混淆", doc.Lines)
	}
	if doc.Lines[0].MS != 1250 || doc.Lines[1].MS != 2400 || doc.Lines[2].MS != 3000 {
		t.Fatal(doc.Lines)
	}
}

func TestOverlaySnapshotStoredLyrics(t *testing.T) {
	notification, err := decodeNotificationSnapshot([]byte(`{"document":{"lines":[{"timeMs":1000,"text":"通知","translation":"译文","syllables":[{"text":"通知"}]}]}}`))
	if err != nil || notification.sessionLRC() != "[00:01.000]通知" || notification.lineText(1000) != "通知" {
		t.Fatal("通知应只保留行时间和正文", notification, err)
	}
	service, err := decodeNotificationSnapshot([]byte(`{"raw":"[00:01.25]本地歌词","format":"LRC"}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(service) != 1 || service[0].TimeMS != 1250 || service[0].Text != "本地歌词" {
		t.Fatal(service)
	}
	if _, err := decodeNotificationSnapshot([]byte(`{"document":`)); err == nil {
		t.Fatal("不应接受截断的通知快照")
	}
	if _, err := decodeOverlaySnapshot([]byte(`{"document":`)); err == nil {
		t.Fatal("不应接受截断的快照")
	}
}

func TestOverlayTimelineSelection(t *testing.T) {
	var precise overlayDocument
	if err := json.Unmarshal([]byte(`{"songId":"s","title":"原曲","artist":"歌手","lines":[{"timeMs":1000,"text":"你好","translation":"译文","syllables":[{"text":"你","startTimeMs":1000,"endTimeMs":2000},{"text":"好","startTimeMs":2500,"endTimeMs":3500}]},{"timeMs":4000,"text":"下一句","syllables":[{"text":"下一句","startTimeMs":4000,"endTimeMs":6000}]}]}`), &precise); err != nil {
		t.Fatal(err)
	}
	plain := overlayDocument{SongID: "s", Lines: []lyricLine{{MS: 1000, Text: "普通"}}}
	for _, pair := range [][2]overlayDocument{{plain, precise}, {precise, plain}, {{SongID: "s"}, precise}} {
		if !chooseOverlayDocument("s", pair[0], pair[1]).precise() {
			t.Fatal("普通行或空文档覆盖了逐字歌词")
		}
	}
	wrong := precise
	wrong.SongID = "other"
	if chooseOverlayDocument("s", plain, wrong).precise() {
		t.Fatal("显示了上一首歌的歌词")
	}
	clock := overlayTimeline{doc: precise}
	var spec overlaySpec
	clock.tick(999, 0, true, true)
	clock.apply(&spec)
	if spec.Primary != "原曲" || spec.Secondary != "歌手" || len(spec.Words) != 0 || !spec.Playing {
		t.Fatal(spec)
	}
	rev := clock.tick(1000, 100, true, true)
	clock.apply(&spec)
	if spec.Primary != "你好" || spec.Secondary != "译文" || len(spec.Words) != 2 || spec.Words[1].StartTimeMS != 2500 {
		t.Fatal(spec)
	}
	if clock.tick(1300, 400, true, true) != rev {
		t.Fatal("同一行重复排版")
	}
	if pos, elapsed := clock.clock(500); pos != 1400 || elapsed != 400 {
		t.Fatal(pos, elapsed)
	}
	clock.tick(1600, 700, false, true)
	if pos, _ := clock.clock(1800); pos != 1600 {
		t.Fatal("暂停后进度变化", pos)
	}
	clock.tick(4500, 1900, true, true)
	clock.apply(&spec)
	if spec.Primary != "下一句" || len(spec.Words) != 1 || spec.Words[0].Text != "下一句" {
		t.Fatal(spec)
	}
	clock.tick(1200, 2000, true, false)
	clock.apply(&spec)
	if spec.Primary != "你好" || spec.Secondary != "" {
		t.Fatal(spec)
	}
	if pos, elapsed := clock.clock(2000); pos != 1200 || elapsed != 0 {
		t.Fatal(pos, elapsed)
	}
}

func TestOverlayTimelineNewSongAndPlainLines(t *testing.T) {
	var spec overlaySpec
	for _, doc := range []overlayDocument{
		chooseOverlayDocument("new", overlayDocument{SongID: "old", Lines: []lyricLine{{Text: "旧歌"}}}, overlayDocument{SongID: "new", Title: "新歌"}),
		{SongID: "new", Lines: []lyricLine{{Text: "新歌"}}},
	} {
		timeline := overlayTimeline{doc: doc}
		for _, playing := range []bool{true, false} {
			timeline.tick(1500, 0, playing, true)
			timeline.apply(&spec)
			if spec.Primary != "新歌" || spec.Playing != playing || len(spec.Words) != 0 {
				t.Fatal(spec)
			}
		}
	}
}

func TestNotificationTimeline(t *testing.T) {
	doc := notificationTimeline{{TimeMS: -10, Text: "忽略"}, {TimeMS: 1250, Text: "在线歌词"}, {TimeMS: 61234, Text: "匹配歌词"}}
	if got := doc.sessionLRC(); got != "[00:01.250]在线歌词\n[01:01.234]匹配歌词" {
		t.Fatal(got)
	}
	for ms, want := range map[int64]string{-11: "", 1249: "忽略", 1250: "在线歌词", 61233: "在线歌词", 61234: "匹配歌词", 90000: "匹配歌词"} {
		if got := doc.lineText(ms); got != want {
			t.Fatal(ms, got)
		}
	}
}
