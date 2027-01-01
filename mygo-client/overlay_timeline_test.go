package main

import (
	"encoding/json"
	"muses/mygo-client/internal/contract"
	"reflect"
	"strings"
	"testing"
)

func BenchmarkNotificationSnapshot(b *testing.B) {
	const row = `{"timeMs":1250,"text":"测试","translation":"译文","syllables":[{"text":"测","startTimeMs":1250,"endTimeMs":1400},{"text":"试","startTimeMs":1400,"endTimeMs":1800}]}`
	for _, tc := range []struct{ name, line string }{{"完整", row}, {"行级", `{"timeMs":1250,"text":"测试"}`}} {
		b.Run(tc.name, func(b *testing.B) {
			data := []byte(`{"document":{"lines":[` + strings.Repeat(tc.line+",", 511) + tc.line + `]}}`)
			b.ReportAllocs()
			for b.Loop() {
				doc, err := decodeNotificationSnapshot(data)
				if err != nil || len(doc) != 512 || doc[511] != (notificationLine{1250, "测试"}) {
					b.Fatal("通知快照解析失败", err)
				}
			}
			b.ReportMetric(float64(len(data)), "wire-B/op")
		})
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
	if err != nil || string(notification.sessionLRC()) != "[00:01.000]通知" || notification.lineText(notification.lineIndex(1000)) != "通知" {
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

func requireOverlaySpec(t *testing.T, timeline *overlayTimeline, revision int64) overlaySpec {
	t.Helper()
	spec, ok := timeline.frameSpec(revision)
	if !ok {
		t.Fatalf("无法读取排版版本 %d", revision)
	}
	return spec
}

func TestOverlayLayoutRevision(t *testing.T) {
	clock := overlayTimeline{line: -1}
	layout := contract.OverlayInput{Width: 1080, Density: 2, Scaled: 2.5, Size: 22, Color: 0xff112233, Accent: 0xff334455}
	first := clock.update(200, 100, true, true, 0, layout)
	spec := requireOverlaySpec(t, &clock, first)
	if spec.Width != 1032 || spec.Density != 2 || spec.Scaled != 2.5 || spec.Color != 0xff112233 || spec.Accent != 0xff334455 {
		t.Fatal(spec)
	}
	if clock.update(300, 200, true, true, 0, layout) != 0 {
		t.Fatal("窗口尚未安装时重复排版")
	}
	if n := testing.AllocsPerRun(100, func() {
		if clock.update(400, 300, true, true, 1032, layout) != 0 {
			t.Fatal("相同布局重复排版")
		}
	}); n != 0 {
		t.Fatalf("稳定轮询发生 %v 次分配", n)
	}
	layout.Width = 1920
	rotated := clock.update(500, 400, true, true, 1032, layout)
	if rotated <= first || requireOverlaySpec(t, &clock, rotated).Width != 1040 {
		t.Fatal("旋转后没有按宽度上限重排")
	}
	if _, ok := clock.frameSpec(first); ok {
		t.Fatal("过期排版任务读取了新布局")
	}
	layout.Controls, layout.Editing, layout.Size = true, true, 30
	styled := clock.update(0, -1, false, false, 1040, layout)
	spec = requireOverlaySpec(t, &clock, styled)
	if !spec.Playing || !spec.Controls || !spec.Editing || spec.Size != 30 || clock.update(0, -1, false, false, 1040, layout) != 0 {
		t.Fatal("样式更新没有去重或改变了播放状态", spec)
	}
	if pos, elapsed := clock.clock(600); pos != 700 || elapsed != 500 {
		t.Fatal("重排重置了播放时钟", pos, elapsed)
	}
	if clock.update(700, 600, false, true, 1040, layout) <= styled || clock.update(700, 700, false, true, 1040, layout) != -1 {
		t.Fatal("暂停后应只重绘已有帧")
	}
}

func TestOverlayTimelineSelection(t *testing.T) {
	var precise overlayDocument
	if err := json.Unmarshal([]byte(`{"songId":"s","title":"原曲","artist":"歌手","lines":[{"timeMs":1000,"text":"你好","translation":"译文","syllables":[{"text":"你","startTimeMs":1000,"endTimeMs":2000},{"text":"好","startTimeMs":2500,"endTimeMs":3500}]},{"timeMs":4000,"text":"下一句","syllables":[{"text":"下一句","startTimeMs":4000,"endTimeMs":6000}]}]}`), &precise); err != nil {
		t.Fatal(err)
	}
	plain := overlayDocument{SongID: "s", Lines: []lyricLine{{MS: 1000, Text: "普通"}}}
	// 逐字页面作为唯一输入时，结果与同时传递页面和后台快照一致。
	solo := chooseOverlayDocument("s", overlayDocument{}, precise)
	if !reflect.DeepEqual(solo, chooseOverlayDocument("s", precise, plain)) {
		t.Fatal("只传逐字文档时丢失了歌曲信息、翻译或音节时间")
	}
	for _, pair := range [][2]overlayDocument{{plain, precise}, {precise, plain}, {{SongID: "s"}, precise}} {
		if !chooseOverlayDocument("s", pair[0], pair[1]).precise() {
			t.Fatal("普通行或空文档覆盖了逐字歌词")
		}
	}
	wrong := precise
	if got := chooseOverlayDocument("s", precise, overlayDocument{SongID: "s", Raw: "[00:01.00]后台"}); got.Title != precise.Title {
		t.Fatal("后台原文覆盖了页面逐字歌词")
	}
	wrong.SongID = "other"
	if chooseOverlayDocument("s", plain, wrong).precise() {
		t.Fatal("显示了上一首歌的歌词")
	}
	clock := overlayTimeline{doc: precise}
	layout := contract.OverlayInput{Width: 384, Density: 1, Scaled: 1, Size: 22}
	tick := func(position, now int64, playing, translation bool) int64 {
		return clock.update(position, now, playing, translation, 360, layout)
	}
	spec := requireOverlaySpec(t, &clock, tick(999, 0, true, true))
	if spec.Primary != "原曲" || spec.Secondary != "歌手" || len(spec.Words) != 0 || !spec.Playing {
		t.Fatal(spec)
	}
	spec = requireOverlaySpec(t, &clock, tick(1000, 100, true, true))
	if spec.Primary != "你好" || spec.Secondary != "译文" || len(spec.Words) != 2 || spec.Words[1].StartTimeMS != 2500 {
		t.Fatal(spec)
	}
	if tick(1300, 400, true, true) != 0 {
		t.Fatal("同一行重复排版")
	}
	if pos, elapsed := clock.clock(500); pos != 1400 || elapsed != 400 {
		t.Fatal(pos, elapsed)
	}
	tick(1600, 700, false, true)
	if pos, _ := clock.clock(1800); pos != 1600 {
		t.Fatal("暂停后进度变化", pos)
	}
	spec = requireOverlaySpec(t, &clock, tick(4500, 1900, true, true))
	if spec.Primary != "下一句" || len(spec.Words) != 1 || spec.Words[0].Text != "下一句" {
		t.Fatal(spec)
	}
	spec = requireOverlaySpec(t, &clock, tick(1200, 2000, true, false))
	if spec.Primary != "你好" || spec.Secondary != "" {
		t.Fatal(spec)
	}
	if pos, elapsed := clock.clock(2000); pos != 1200 || elapsed != 0 {
		t.Fatal(pos, elapsed)
	}
}

func TestOverlayTimelineNewSongAndPlainLines(t *testing.T) {
	layout := contract.OverlayInput{Width: 384, Density: 1, Scaled: 1, Size: 22}
	for _, doc := range []overlayDocument{
		chooseOverlayDocument("new", overlayDocument{SongID: "old", Lines: []lyricLine{{Text: "旧歌"}}}, overlayDocument{SongID: "new", Title: "新歌"}),
		{SongID: "new", Lines: []lyricLine{{Text: "新歌"}}},
	} {
		timeline := overlayTimeline{doc: doc}
		for _, playing := range []bool{true, false} {
			spec := requireOverlaySpec(t, &timeline, timeline.update(1500, 0, playing, true, 360, layout))
			if spec.Primary != "新歌" || spec.Playing != playing || len(spec.Words) != 0 {
				t.Fatal(spec)
			}
		}
	}
}

func BenchmarkNotificationSessionLRC(b *testing.B) {
	lines := make(notificationTimeline, 512)
	for i := range lines {
		lines[i] = notificationLine{TimeMS: int64(i) * 1200, Text: "测试歌词"}
	}
	b.ReportAllocs()
	for b.Loop() {
		if len(lines.sessionLRC()) != len(lines)*(12+len("测试歌词"))-1 {
			b.Fatal("车机歌词长度异常")
		}
	}
}

func TestNotificationTimeline(t *testing.T) {
	doc := notificationTimeline{{TimeMS: -10, Text: "忽略"}, {TimeMS: 1250, Text: "在线歌词"}, {TimeMS: 61234, Text: "匹配歌词"}}
	if got := string(doc.sessionLRC()); got != "[00:01.250]在线歌词\n[01:01.234]匹配歌词" {
		t.Fatal(got)
	}
	boundary := notificationTimeline{{0, ""}, {599999, "甲"}, {600001, "乙"}, {6000000, " 丙 "}, {-1, "忽略"}}
	if got := string(boundary.sessionLRC()); got != "[00:00.000]\n[09:59.999]甲\n[10:00.001]乙\n[100:00.000] 丙 " {
		t.Fatal(got)
	}
	for ms, want := range map[int64]string{-11: "", 1249: "忽略", 1250: "在线歌词", 61233: "在线歌词", 61234: "匹配歌词", 90000: "匹配歌词"} {
		if got := doc.lineText(doc.lineIndex(ms)); got != want {
			t.Fatal(ms, got)
		}
	}
}

func TestNotificationLineIndex(t *testing.T) {
	doc := notificationTimeline{
		{100, "  首行 "}, {300, "同一时间的旧行"}, {300, "下一行"}, {400, "　\t "}, {500, "尾行"},
	}
	for _, tc := range []struct {
		ms    int64
		index int
		text  string
	}{
		{99, -1, ""}, {100, 0, "首行"}, {299, 0, "首行"}, {300, 2, "下一行"},
		{400, -1, ""}, {500, 4, "尾行"}, {150, 0, "首行"},
	} {
		i := doc.lineIndex(tc.ms)
		if i != tc.index || doc.lineText(i) != tc.text {
			t.Fatalf("%d 毫秒定位到第 %d 行，文本为 %q", tc.ms, i, doc.lineText(i))
		}
	}
	if doc.lineText(len(doc)) != "" || notificationTimeline(nil).lineIndex(0) != -1 {
		t.Fatal("空会话或越界行不应返回歌词")
	}
	if n := testing.AllocsPerRun(100, func() {
		if doc.lineIndex(200) != 0 {
			t.Fatal("同行采样的索引发生变化")
		}
	}); n != 0 {
		t.Fatalf("通知歌词定位发生 %v 次分配", n)
	}
}
