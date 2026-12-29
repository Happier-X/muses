package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestPlaybackLoading(t *testing.T) {
	v := &screen{
		player:              ui.NewSignalFunc(state{}, nil),
		trackCommandPending: ui.NewSignal(false),
		nativeOpening:       ui.NewSignal(false),
	}
	v.player.Set(state{IsBuffering: true})
	if v.playbackLoading() {
		t.Fatal("播放器连接中但没有曲目时，不应显示歌曲加载")
	}
	v.trackCommandPending.Set(true)
	if !v.playbackLoading() {
		t.Fatal("首曲请求发出后应显示加载")
	}
	v.trackCommandPending.Set(false)
	v.player.Set(state{SongID: "当前曲", IsBuffering: true})
	if !v.playbackLoading() {
		t.Fatal("当前曲目缓冲时应显示加载")
	}
	v.player.Set(state{SongID: "当前曲"})
	v.nativeOpening.Set(true)
	if !v.playbackLoading() {
		t.Fatal("桌面端打开下一曲时应显示加载")
	}
	v.nativeOpening.Set(false)
	if v.playbackLoading() {
		t.Fatal("打开结束后应恢复播放控件")
	}
}

func TestMiniLyricsVisibilityAndSeek(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := state{SongID: "a", PositionMs: 1500}
		v := &screen{player: ui.NewSignalFunc(p, nil), preferences: ui.NewSignalFunc(playbackSettings{MiniLyrics: true}, nil)}
		requests := make(chan string, 8)
		var current miniLyricSubtitle
		tt := ui.NewTester(func() {
			lyric := v.observeMiniLyrics(func(ctx context.Context, id string) ([]lyricLine, error) {
				requests <- id
				if id == "plain" {
					return []lyricLine{{MS: -1, Text: "纯文本"}}, nil
				}
				return []lyricLine{{MS: 500, Text: "第一行"}, {MS: 2500, Text: " "}, {MS: 3500, Text: "末行"}}, nil
			})
			ui.Watch(lyric, func(value, _ miniLyricSubtitle) { current = value })
		}, 420, 640)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		check := func(text string, progress float32) {
			t.Helper()
			tt.Frame()
			if current.text != text || current.progress != progress {
				t.Fatalf("期待 %q 进度 %v，实际 %+v", text, progress, current)
			}
		}
		check("第一行", .5)
		tt.SetWindowHidden(true)
		tt.Frame()
		p.PositionMs = 6000
		v.player.Set(p)
		check("第一行", .5)
		tt.SetWindowHidden(false)
		check("末行", timedLyricProgress(2500, 5000))
		if len(requests) != 1 {
			t.Fatal("恢复窗口不应重新请求歌词")
		}
		p.PositionMs = 2700
		v.player.Set(p)
		check("", 0)
		p.PositionMs = 1500
		v.player.Set(p)
		check("第一行", .5)
		p.PositionMs = 1800
		v.player.Set(p)
		check("第一行", timedLyricProgress(1300, 2000))
		p.SongID = "plain"
		v.player.Set(p)
		tt.Frame()
		flushUI(tt)
		check("", 0)
		if len(requests) != 2 {
			t.Fatal("切歌应只读取一次新歌词")
		}
	})
}

func TestMiniLyricsReuseLoadedLineDuringTransition(t *testing.T) {
	v := &screen{
		player:      ui.NewSignalFunc(state{SongID: "first", PositionMs: 1000}, nil),
		preferences: ui.NewSignalFunc(playbackSettings{MiniLyrics: true}, nil),
	}
	transition := ui.NewSignal(false)
	requests := make(chan string, 8)
	tt := ui.NewTester(func() {
		lyric := v.observeMiniLyrics(func(_ context.Context, id string) ([]lyricLine, error) {
			requests <- id
			return []lyricLine{
				{MS: 500, Text: "引子"},
				{MS: 1000, Text: "歌词 " + id, Syllables: []lyricWord{{StartTimeMS: 3000}}},
			}, nil
		})
		ui.DynamicOn(transition.Get, func(moving bool) { v.miniPlayerSubtitle(false, moving, lyric) })
	}, 400, 600)
	defer checkAndCloseUI(t, tt)
	waitText(t, tt, "歌词 first")
	transition.Set(true)
	tt.Frame()
	if !tt.HasExactText("歌词 first") || len(requests) != 1 {
		t.Fatal("转场应立即沿用已经加载的歌词，不重复请求")
	}
	v.player.Set(state{SongID: "second", PositionMs: 1000})
	waitText(t, tt, "歌词 second")
	if tt.HasExactText("歌词 first") || len(requests) != 2 {
		t.Fatal("切歌后应显示新歌词，每首歌只请求一次")
	}
}

func TestLyrics(t *testing.T) {
	lines := parseLyrics("\ufeff[ar:人]\r\n[offset:+100]\n[00:02.345][00:01.2]风\n[00:01.20]Wind\n[00:03]<00:03.00>雨")
	want := []lyricLine{{MS: 1100, Text: "风\nWind"}, {MS: 2245, Text: "风"}, {MS: 2900, Text: "雨"}}
	if !reflect.DeepEqual(lines, want) {
		t.Fatal(lines)
	}
	for _, tc := range []struct {
		ms    int64
		index int
	}{{0, -1}, {1100, 0}, {2244, 0}, {2245, 1}, {10000, 2}, {1200, 0}} {
		if n := activeLine(lines, tc.ms); n != tc.index {
			t.Fatalf("%d ms: %d", tc.ms, n)
		}
	}
	if got := parseLyrics("[250,500](250,250,0)好(500,250)啊"); len(got) != 1 || got[0].MS != 250 || got[0].Text != "好啊" {
		t.Fatal(got)
	}
	plain := parseLyrics("首行\r\n次行")
	if len(plain) != 2 || activeLine(plain, 3000) != -1 || len(parseLyrics("[ti:空]\n  ")) != 0 {
		t.Fatal(plain)
	}
}

func TestTimedLyricsWireAndClock(t *testing.T) {
	var doc lyrics
	if err := json.Unmarshal([]byte(`{"lines":[
		{"ms":500,"text":"引子"},
		{"timeMs":1000,"durationMs":4000,"text":"春风","syllables":[{"text":"春","startTimeMs":1200,"endTimeMs":1400}]},
		{"timeMs":1000,"text":"Spring breeze"}
	]}`), &doc); err != nil {
		t.Fatal(err)
	}
	lines := groupLines(doc.Lines)
	if len(lines) != 2 || lines[0].MS != 500 || lines[1].MS != 1000 ||
		lines[1].DurationMS != 4000 || lines[1].Translation != "Spring breeze" {
		t.Fatal(lines)
	}
	if activeLine(lines, 1100) != 0 || activeLine(lines, 1200) != 1 {
		t.Fatal("提前切换了有前奏的歌词行")
	}
	if lyricLineAtStart(lines, 1000) != 1 {
		t.Fatal("迷你条和桌面歌词应在行时间到达时切换")
	}
	lines[1].RomanizationSyllables, lines[1].Syllables = lines[1].Syllables, nil
	if activeLine(lines, 1100) != 0 || activeLine(lines, 1200) != 1 {
		t.Fatal("原文没有音节时间时，沉浸页应按首个注音音节切换")
	}
	lines[1].Syllables, lines[1].RomanizationSyllables = lines[1].RomanizationSyllables, nil
	if word := lines[1].Syllables[0]; word.Progress(1100) != 0 || word.Progress(1300) != 0.5 || word.Progress(1400) != 1 {
		t.Fatal(word)
	}
	now := time.Now()
	sample := state{IsPlaying: true, PositionMs: 1200, DurationMs: 1800, SampledAt: now}
	if sample.positionAt(now.Add(100*time.Millisecond)) != 1300 || sample.positionAt(now.Add(time.Second)) != 1800 {
		t.Fatal("播放时钟与媒体进度不一致")
	}
	sample.IsPlaying = false
	if sample.positionAt(now.Add(time.Second)) != 1200 {
		t.Fatal("暂停时歌词进度继续移动")
	}
}

func TestOverlappingLyricsKeepTimedAccompaniment(t *testing.T) {
	var doc lyrics
	if err := json.Unmarshal([]byte(`{"lines":[
		{"timeMs":1000,"durationMs":1000,"text":"第一声部","accompaniment":[
			{"timeMs":1700,"text":"和声","syllables":[{"text":"和声","startTimeMs":1700,"endTimeMs":3200}]}
		]},
		{"timeMs":2400,"durationMs":1500,"text":"第二声部"}
	]}`), &doc); err != nil {
		t.Fatal(err)
	}
	lines := groupLines(doc.Lines)
	ends, maxEnds := lyricLineEnds(lines)
	if len(lines[0].Accompaniment) != 1 || lines[0].Accompaniment[0].MS != 1700 || ends[0] != 3200 {
		t.Fatalf("和声时间未保留：%+v，结束时间 %v", lines, ends)
	}
	if i := firstActiveLyricLine(lines, maxEnds, 2600); i != 0 || ends[1] <= 2600 {
		t.Fatal("重叠区间应保留两个声部，焦点保持在较早的行")
	}
	if i := firstActiveLyricLine(lines, maxEnds, 3200); i != 1 {
		t.Fatalf("和声结束后焦点未移到下一行：%d", i)
	}
}

func TestDuetAgentsAndEarlyAccompaniment(t *testing.T) {
	var doc lyrics
	if err := json.Unmarshal([]byte(`{"lines":[
		{"timeMs":6000,"text":"主唱","agentId":"v1","accompaniment":[
			{"timeMs":5400,"text":"先唱","agentId":"v2","flipped":true},
			{"timeMs":6500,"text":"后唱","agentId":"v2","flipped":true}
		]},
		{"timeMs":6000,"text":"对唱","agentId":"v2","flipped":true}
	]}`), &doc); err != nil {
		t.Fatal(err)
	}
	lines := groupLines(doc.Lines)
	if len(lines) != 2 || lines[0].Flipped || !lines[1].Flipped || !lines[0].Accompaniment[0].Flipped {
		t.Fatalf("同一时间的对唱声部或对齐方向丢失：%+v", lines)
	}
	gaps := sourceLyricInterludes(lines)
	if len(gaps) != 1 || gaps[0].nextMS != 5400 {
		t.Fatalf("前奏提示应在伴唱开始时退出：%+v", gaps)
	}
	tt := ui.NewTester(func() {
		lyricsView(lines, func() int64 { return 6200 }, func() bool { return true }, func() playbackSettings { return playbackSettings{} },
			func() s.Color { return s.RGB(255, 255, 255) }, nil, nil)
	}, 320, 260)
	defer checkAndCloseUI(t, tt)
	tt.Advance(400 * time.Millisecond)
	before, beforeOK := tt.Find("先唱")
	lead, leadOK := tt.Find("主唱")
	after, afterOK := tt.Find("后唱")
	if !beforeOK || !leadOK || !afterOK || before.Y >= lead.Y || lead.Y >= after.Y {
		t.Fatalf("伴唱应按开始时间分列主唱前后：%+v %+v %+v", before, lead, after)
	}
}

func TestTimedRomanizationKeepsIndependentWordTimes(t *testing.T) {
	var line lyricLine
	if err := json.Unmarshal([]byte(`{"timeMs":1000,"text":"星空","durationMs":500,
		"romanizationSyllables":[
			{"text":"xing ","startTimeMs":1100,"endTimeMs":1400},
			{"text":"kong","startTimeMs":1500,"endTimeMs":1900}
		]}`), &line); err != nil {
		t.Fatal(err)
	}
	annotation := romanizedLine(line)
	if annotation.Text != "xing kong" || len(annotation.Syllables) != 2 || lyricAuthoredEnd(line) != 1900 {
		t.Fatalf("注音或时间未保留：%+v", annotation)
	}
	var progress []float32
	visitLyricFragments(annotation, func(_ string, word *lyricWord) {
		if word != nil {
			progress = append(progress, word.Progress(1450))
		}
	})
	if !reflect.DeepEqual(progress, []float32{1, 0}) {
		t.Fatalf("注音未按自身时间高亮：%v", progress)
	}
}

func TestInlineRubyAppearsAboveItsWord(t *testing.T) {
	var line lyricLine
	if err := json.Unmarshal([]byte(`{"timeMs":1000,"text":"星空","syllables":[
		{"text":"星","startTimeMs":1000,"endTimeMs":1800,"ruby":[
			{"text":"ほし","startTimeMs":1200,"endTimeMs":1800}
		]},
		{"text":"空","startTimeMs":1800,"endTimeMs":2400}
	]}`), &line); err != nil {
		t.Fatal(err)
	}
	show := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		lyricVoiceText(line, 24, func() int64 { return 1500 },
			func() playbackSettings { return playbackSettings{Romanization: show.Get()} },
			func() s.Color { return s.RGB(255, 255, 255) }, func() bool { return true })
	}, 200, 100)
	defer checkAndCloseUI(t, tt)
	base, baseOK := tt.Find("星")
	ruby, rubyOK := tt.Find("ほし")
	if !baseOK || !rubyOK || ruby.Y >= base.Y {
		t.Fatalf("注音应显示在主字上方，主字 %+v，注音 %+v", base, ruby)
	}
	show.Set(false)
	tt.Frame()
	if _, ok := tt.Find("ほし"); ok {
		t.Fatal("关闭音译后仍显示行内注音")
	}
}

func TestLyricFillClipFollowsTextDirection(t *testing.T) {
	origin := ui.Rect{X: 100, Y: 200}
	piece := lyricFillPiece{bounds: ui.Rect{X: 12, Y: 24, W: 32, H: 20}}
	if got := piece.clip(origin, 4, 12); got != (ui.Rect{X: 116, Y: 224, W: 8, H: 20}) {
		t.Fatalf("从左到右的高亮区域为 %+v", got)
	}
	piece.rtl = true
	if got := piece.clip(origin, 4, 12); got != (ui.Rect{X: 132, Y: 224, W: 8, H: 20}) {
		t.Fatalf("从右到左的高亮区域为 %+v", got)
	}
}

func TestLyricFadeMovesAcrossWrappedPieces(t *testing.T) {
	const width, fade = 50, 10
	first := lyricFillPiece{bounds: ui.Rect{W: 20, H: 24}}
	second := lyricFillPiece{bounds: ui.Rect{Y: 24, W: 30, H: 24}}
	start := lyricFillBands(width, fade, 0)
	if start[len(start)-1].end != 0 {
		t.Fatalf("词刚开始时应完全未点亮：%+v", start)
	}
	middle := lyricFillBands(width, fade, .5)
	if got := first.clip(ui.Rect{}, middle[0].start, middle[0].end); got.W != 20 {
		t.Fatalf("首段应完全点亮：%+v", got)
	}
	band := middle[1]
	if got := second.clip(ui.Rect{}, band.start-first.bounds.W, band.end-first.bounds.W); got != (ui.Rect{Y: 24, W: 2, H: 24}) {
		t.Fatalf("渐变应延续到换行后的字形：%+v", got)
	}
	for i := 1; i < len(middle); i++ {
		if middle[i-1].end != middle[i].start || middle[i-1].opacity <= middle[i].opacity {
			t.Fatalf("渐变带应连续变暗：%+v", middle)
		}
	}
	end := lyricFillBands(width, fade, 1)
	if end[0].end != width {
		t.Fatalf("词唱完时应完全点亮：%+v", end)
	}
}

func TestLyricGlowFollowsSustainedSyllables(t *testing.T) {
	short := lyricGlowStrength(lyricWord{Text: "星", EndTimeMS: 999})
	long := lyricGlowStrength(lyricWord{Text: "星", EndTimeMS: 2000})
	latin := lyricGlowStrength(lyricWord{Text: "stay", EndTimeMS: 3000})
	if short != 0 || long <= short || latin <= long {
		t.Fatalf("发光应只出现在符合条件的长音上：%f、%f、%f", short, long, latin)
	}
	if lyricGlowOpacity(0) != 0 || lyricGlowOpacity(.5) != 1 || lyricGlowOpacity(1) != 0 {
		t.Fatal("发光应从零开始，在中段达到峰值，并在结束时消失")
	}
}

func TestLyricWordPoseLiftsAndScalesAroundItsCenter(t *testing.T) {
	center := ui.Point{X: 80, Y: 40}
	if lyricWordPose(0, 20, .5, center) != ui.Identity || lyricWordPose(1, 20, .5, center) != ui.Identity {
		t.Fatal("字形应在音节起止时回到原位")
	}
	ordinary := lyricWordPose(.5, 20, 0, center)
	if ordinary != (ui.Matrix{A: 1, D: 1, Y: -1}) {
		t.Fatalf("普通音节应仅上浮：%+v", ordinary)
	}
	emphasized := lyricWordPose(.5, 20, .5, center)
	if emphasized.A <= 1 || emphasized.D != emphasized.A ||
		!closeLyricPosition(emphasized.A*center.X+emphasized.X, center.X) ||
		!closeLyricPosition(emphasized.D*center.Y+emphasized.Y, center.Y-1) {
		t.Fatalf("长音应围绕上浮后的中心缩放：%+v", emphasized)
	}
}

func closeLyricPosition(a, b float32) bool {
	return a-b < .001 && b-a < .001
}

func TestLyricStaggerProgressStartsClustersInOrder(t *testing.T) {
	const clusters = 4
	if first, last := lyricStaggerProgress(.2, 0, clusters), lyricStaggerProgress(.2, clusters-1, clusters); first <= 0 || last != 0 {
		t.Fatalf("前面的字形应先起动：首字 %f，尾字 %f", first, last)
	}
	for index := 1; index < clusters; index++ {
		before := lyricStaggerProgress(.5, index-1, clusters)
		current := lyricStaggerProgress(.5, index, clusters)
		if current >= before || lyricStaggerProgress(1, index, clusters) != 1 {
			t.Fatalf("字形 %d 应错峰并在音节结束时归位", index)
		}
	}
}

func BenchmarkLyricFillLayout(b *testing.B) {
	const count = 80
	line := lyricLine{Text: strings.Repeat("星", count), Syllables: make([]lyricWord, count)}
	for i := range line.Syllables {
		line.Syllables[i] = lyricWord{Text: "星", StartTimeMS: int64(i * 100), EndTimeMS: int64((i + 1) * 100)}
	}
	for _, single := range []bool{false, true} {
		b.Run(fmt.Sprintf("single=%t", single), func(b *testing.B) {
			shape := ui.TextShape{Width: 360}
			options := lyricFillOptions{motion: true}
			if single {
				shape = ui.TextShape{}
				options = lyricFillOptions{singleLine: true, orderedWords: true, shadow: ui.TextShadow(0, 1, 3, s.RGB(0, 0, 0))}
			}
			style := s.FontSize(22)
			b.ReportAllocs()
			for b.Loop() {
				shapeLyricFill(line, style, shape, options)
			}
		})
	}
}

func TestSingleLineLyricFillNormalizesTimedLineBreaks(t *testing.T) {
	const text = "星\r\n空"
	line := lyricLine{Text: text, Syllables: []lyricWord{{Text: text, StartTimeMS: 1000, EndTimeMS: 2000}}}
	style := s.FontSize(22)
	width, height, _ := shapeLyricFill(line, style, ui.TextShape{}, lyricFillOptions{singleLine: true})
	want := ui.ShapeRichText([]ui.Span{{Text: "星 空"}}, style, 0)
	if width != want.Width || height != want.Height {
		t.Fatalf("悬浮歌词应排成单行：得到 %f × %f，预期 %f × %f", width, height, want.Width, want.Height)
	}
	for _, parts := range [][]string{
		{"星", "\r\n", "空"},
		{"星\r", "\n空"},
		{"星", "\r", "\n", "空"},
		{"星\r", "\n", "\n空"},
		{"星\r", "月", "\n空"},
		{"星\r", "\nשלום"},
	} {
		line := lyricLine{Text: strings.Join(parts, "")}
		for _, part := range parts {
			line.Syllables = append(line.Syllables, lyricWord{Text: part})
		}
		width, height, _ := shapeLyricFill(line, style, ui.TextShape{}, lyricFillOptions{
			singleLine: true, orderedWords: true, shadow: ui.TextShadow(0, 1, 3, s.RGB(0, 0, 0)),
		})
		want := ui.ShapeRichText([]ui.Span{{Text: marqueeLineBreaks.Replace(line.Text)}}, style, 0)
		if width != want.Width || height != want.Height {
			t.Errorf("分音节排版 %q 与整行不一致，得到 %f × %f，预期 %f × %f", parts, width, height, want.Width, want.Height)
		}
	}
}

func TestPlaybackClockPlainLyricsIgnorePosition(t *testing.T) {
	position := ui.NewSignal[int64](0)
	reads := 0
	tt := ui.NewTester(func() {
		lyricsView(parseLyrics("无时间戳的第一行\n第二行"), func() int64 {
			reads++
			return position.Get()
		}, func() bool { return true }, func() playbackSettings { return playbackSettings{} },
			func() s.Color { return s.RGB(255, 255, 255) }, nil, nil)
	}, 360, 480)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	for _, ms := range []int64{500, 1000, 3100, 200} {
		position.Set(ms)
		tt.Frame()
	}
	if !tt.HasExactText("无时间戳的第一行") || !tt.HasExactText("第二行") {
		t.Fatal("纯文本歌词未正常显示")
	}
	if reads != 0 {
		t.Fatalf("纯文本歌词读取了 %d 次播放位置", reads)
	}
}

func TestTimedLyricMarqueeProgress(t *testing.T) {
	const duration = 4000
	for _, sample := range []struct {
		position int64
		progress float32
	}{{-200, 0}, {500, 0}, {2000, .5}, {3500, 1}, {5000, 1}, {500, 0}} {
		if actual := timedLyricProgress(sample.position, duration); actual != sample.progress {
			t.Errorf("进度 %d 毫秒时得到 %f，预期 %f", sample.position, actual, sample.progress)
		}
	}
}

func waitText(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); {
		tt.Frame()
		if tt.HasExactText(text) {
			return
		}
		time.Sleep(time.Millisecond * 5)
	}
	t.Fatalf("未显示 %q: %q", text, tt.Texts())
}

func TestTrackChangeLyricPageReuse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		id := ui.NewSignal("甲")
		visible := ui.NewSignal(false)
		revision := ui.NewSignal[int64](0)
		requests := make(chan string, 10)
		canceled := make(chan struct{})
		tt := ui.NewTester(func() {
			ui.DynamicOn(id.Get, func(key string) {
				page := playerLyricPage(key, func(ctx context.Context, song string) ([]lyricLine, error) {
					requests <- song
					switch len(requests) {
					case 1:
						<-ctx.Done()
						close(canceled)
						return []lyricLine{{Text: "过期结果"}}, nil
					case 3:
						return nil, nil
					}
					return []lyricLine{{Text: fmt.Sprint(song, len(requests))}}, nil
				})
				ui.Show(visible, func() {
					ui.DynamicOn(revision.Get, func(epoch int64) {
						page(epoch, func(lines []lyricLine) {
							if len(lines) > 0 {
								ui.Text(lines[0].Text)
							}
						})
					})
				})
			})
		}, 320, 420)
		defer checkAndCloseUI(t, tt)
		check := func(open bool, count int, text string) {
			t.Helper()
			visible.Set(open)
			flushUI(tt)
			if len(requests) != count || (text != "" && !tt.HasExactText(text)) || tt.HasExactText("过期结果") {
				t.Fatalf("预期 %d 次请求并显示 %q，实际 %d 次，界面 %v", count, text, len(requests), tt.Texts())
			}
		}
		check(false, 0, "")
		check(true, 1, "")
		check(false, 1, "")
		select {
		case <-canceled:
		default:
			t.Fatal("退出歌词页未取消请求")
		}
		check(true, 2, "甲2")
		check(false, 2, "")
		check(true, 2, "甲2")
		revision.Set(1)
		check(true, 3, "")
		check(false, 3, "")
		check(true, 4, "甲4")
		id.Set("乙")
		check(true, 5, "乙5")
	})
}

func TestTrackChangeDropsLateReply(t *testing.T) {
	id := ui.NewSignal("first")
	started := make(chan context.Context, 1)
	release := make(chan struct{})
	finished := make(chan struct{})
	fetch := func(ctx context.Context, key string) (string, error) {
		if key == "first" {
			started <- ctx
			<-release
			close(finished)
		}
		return key, nil
	}
	tt := ui.NewTester(func() {
		ui.DynamicOn(id.Get, func(key string) {
			loadPart(key, fetch, func(value string) { ui.Text(value) })
		})
	}, 320, 420)
	defer checkAndCloseUI(t, tt)
	var old context.Context
	select {
	case old = <-started:
	case <-time.After(time.Second):
		t.Fatal("未加载")
	}
	id.Set("next")
	tt.Frame()
	select {
	case <-old.Done():
	case <-time.After(time.Second):
		t.Fatal("旧请求未取消")
	}
	waitText(t, tt, "next")
	close(release)
	<-finished
	for range 4 {
		tt.Frame()
	}
	if tt.HasExactText("first") || !tt.HasExactText("next") {
		t.Fatal(tt.Texts())
	}
}

func TestLyricsFollowProgress(t *testing.T) {
	var lines []lyricLine
	for i := range 100 {
		lines = append(lines, lyricLine{MS: int64(i * 1000), Text: fmt.Sprintf("歌词 %d", i)})
	}
	p := ui.NewSignal[int64](0)
	tt := ui.NewTester(func() {
		lyricsView(lines, p.Get, func() bool { return true }, func() playbackSettings { return playbackSettings{Translation: true, Romanization: true} },
			func() s.Color { return s.RGB(255, 255, 255) }, nil, nil)
	}, 300, 180)
	defer checkAndCloseUI(t, tt)
	for _, i := range []int{0, 1, 2, 78, 79, 99, 3} {
		p.Set(int64(i * 1000))
		tt.Advance(650 * time.Millisecond)
		bounds, ok := tt.Find(lines[i].Text)
		if !ok {
			t.Fatalf("%d: %q", i, tt.Texts())
		}
		if delta := bounds.Y + bounds.H/2 - 180*lyricFocusFraction; delta < -6 || delta > 6 {
			t.Errorf("第 %d 行偏离歌词焦点 %.1f 像素", i, delta)
		}
	}
}

func TestLyricsScrollWithoutScrollbar(t *testing.T) {
	var raw string
	for i := range 48 {
		raw += fmt.Sprintf("[00:%02d.00]第 %d 行\n", i, i)
	}
	lines := groupLines(storedLyrics(raw, "lrc"))
	var region lyricDismissRegion
	tt := ui.NewTester(func() {
		lyricsView(lines, func() int64 { return 8000 }, func() bool { return false },
			func() playbackSettings { return playbackSettings{} },
			func() s.Color { return s.RGB(255, 255, 255) }, &region, nil)
	}, 360, 540)
	defer checkAndCloseUI(t, tt)
	tt.Advance(time.Second)
	tt.SetPreferences(ui.Preferences{AlwaysShowScrollbars: true})
	tt.MoveTo(ui.Point{X: 357, Y: 270})
	tt.Frame()
	img := tt.Image()
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := img.Bounds().Dx() - 12; x < img.Bounds().Dx(); x++ {
			if img.RGBAAt(x, y) != img.RGBAAt(img.Bounds().Dx()-20, y) {
				t.Fatal("歌词右侧出现了滚动条")
			}
		}
	}
	start := region.scroll.Y()
	tt.Scroll(ui.Point{X: 180, Y: 270}, 0, 100)
	tt.Frame()
	if region.scroll.Y() <= start {
		t.Fatal("隐藏滚动条后仍应允许滚轮浏览歌词")
	}
}

func TestPlayerLyricsResumeAfterTouchAndDelayedSample(t *testing.T) {
	var raw string
	for i := range 48 {
		raw += fmt.Sprintf("[00:%02d.00]测试第 %d 行\n", i, i)
	}
	lines := groupLines(storedLyrics(raw, "lrc"))
	v := &screen{player: ui.NewSignalFunc(state{}, nil)}
	var region lyricDismissRegion
	var position func() int64
	tt := ui.NewTester(func() {
		position = v.lyricPosition("local")
		lyricsView(lines, position, func() bool { return v.player.Get().IsPlaying },
			func() playbackSettings { return playbackSettings{} },
			func() s.Color { return s.RGB(255, 255, 255) }, &region, func(int64) {})
	}, 360, 540)
	defer checkAndCloseUI(t, tt)
	sample := func(ms int64, playing bool) {
		v.player.Set(state{SongID: "local", PositionMs: ms, DurationMs: 48000, IsPlaying: playing, SampledAt: tt.Now()})
		tt.Frame()
	}
	check := func(i int) {
		t.Helper()
		r, ok := tt.Find(lines[i].Text)
		if !ok || math.Abs(float64(r.Y+r.H/2-540*lyricFocusFraction)) > 8 {
			t.Fatalf("第 %d 行未恢复跟随，位置 %+v，当前时间 %d", i, r, position())
		}
	}
	sample(8000, true)
	tt.Advance(700 * time.Millisecond)
	check(8)
	tt.FingerDown(ui.Point{X: 160, Y: 420})
	tt.FingerMove(ui.Point{X: 160, Y: 250})
	tt.FingerMove(ui.Point{X: 160, Y: 130})
	tt.FingerUp(ui.Point{X: 160, Y: 130})
	tt.Advance(300 * time.Millisecond)
	if region.scroll.Y() < 700 {
		t.Fatal("手动滑动应允许浏览后续歌词")
	}
	tt.Advance(5 * time.Second)
	check(9)
	sample(29000, true)
	tt.Advance(700 * time.Millisecond)
	check(29)
	tt.Advance(time.Second)
	check(30)
	sample(5000, false)
	tt.Advance(time.Second)
	check(5)
}

func TestLyricRowDelaysSkipOutgoingRowsAndTaperPastFocus(t *testing.T) {
	rows := []visibleLyricRow{{1, 20}, {2, 45}, {3, 70}, {4, 95}, {5, 120}}
	step := 50 * time.Millisecond
	want := []time.Duration{0, 0, step, 2 * step, 2*step + step*20/21}
	if delays := lyricRowDelays(rows, 3, 40); !reflect.DeepEqual(delays, want) {
		t.Fatalf("移出视口的歌词不应累积延迟，焦点后的间隔应逐步减少：得到 %v，预期 %v", delays, want)
	}
}

func TestLyricFollowSpringMatchesPhrasePace(t *testing.T) {
	fast := lyricFollowSpring(100, false).Spring
	slow := lyricFollowSpring(800, false).Spring
	returning := lyricFollowSpring(100, true).Spring
	if fast.Stiffness <= slow.Stiffness || slow.Stiffness <= returning.Stiffness {
		t.Fatalf("快速切句应使用更紧的弹簧，回到播放位置应更柔和：%+v、%+v、%+v", fast, slow, returning)
	}
	if lyricFollowSpring(1500, false).Spring != slow || lyricFollowSpring(0, false).Spring != returning {
		t.Fatal("过长的句间隔应限制到上限，缺少间隔时应使用柔和过渡")
	}
}

func TestLyricInterludes(t *testing.T) {
	lines := []lyricLine{
		{MS: 5000, DurationMS: 1000},
		{MS: 10000, Syllables: []lyricWord{{EndTimeMS: 12000}}},
		{MS: 17000},
	}
	got := sourceLyricInterludes(lines)
	want := []lyricInterlude{
		{startMS: 0, countdownEndMS: 4750, nextMS: 5000, nextLine: 0},
		{startMS: 12000, countdownEndMS: 16750, nextMS: 17000, nextLine: 2},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("间奏结果为 %+v，预期 %+v", got, want)
	}
	for _, sample := range []struct {
		at   int64
		want int
	}{{0, 0}, {4999, 0}, {5000, -1}, {11999, -1}, {12000, 1}, {17000, -1}} {
		if index := activeLyricInterlude(got, sample.at); index != sample.want {
			t.Errorf("%d 毫秒时的间奏编号为 %d，预期 %d", sample.at, index, sample.want)
		}
	}
}

func TestInactiveLyricFocusUsesActiveGroupDistance(t *testing.T) {
	before := inactiveLyricFocus(2, 3, 4, 1200, true)
	after := inactiveLyricFocus(5, 3, 4, 1200, true)
	if before.blur != 3 || after.blur != 2 || before.scale != .97 || after.scale != .97 {
		t.Fatalf("对唱组前后的歌词应按活跃边界计算模糊：%+v、%+v", before, after)
	}
	narrow := inactiveLyricFocus(5, 3, 4, 320, false)
	if narrow.blur != 1.6 || narrow.scale != 1 {
		t.Fatalf("窄屏应减轻模糊，暂停应恢复原字号：%+v", narrow)
	}
	if distant := inactiveLyricFocus(50, 3, 4, 1200, true); distant.blur != 5 {
		t.Fatalf("远处歌词的模糊应限制在上限：%+v", distant)
	}
}

func TestLyricsClickSeeksToLine(t *testing.T) {
	target := int64(-1)
	lines := []lyricLine{{MS: 0, Text: "第一句"}, {MS: 1400, Text: "第二句"}}
	tt := ui.NewTester(func() {
		lyricsView(lines, func() int64 { return 0 }, func() bool { return true }, func() playbackSettings { return playbackSettings{} },
			func() s.Color { return s.RGB(255, 255, 255) }, nil, func(ms int64) {
				target = ms
			})
	}, 300, 200)
	defer checkAndCloseUI(t, tt)
	if err := tt.Click("第二句"); err != nil {
		t.Fatal(err)
	}
	if target != 1400 {
		t.Fatalf("跳转到 %d 毫秒，预期 1400 毫秒", target)
	}
}
