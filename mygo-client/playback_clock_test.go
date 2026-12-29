package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPlaybackClockTrackSource(t *testing.T) {
	p := state{SongID: "a"}
	v := &screen{player: ui.NewSignalFunc(p, nil), songs: ui.NewSignal(&library{}), queueAdded: map[string]song{"a": {ID: "a", Title: "队列"}}}
	var displayed song
	reads := 0
	tt := ui.NewTester(func() {
		v.bindPlayerStatus()
		ui.Watch(func() song { reads++; return v.currentTrack() }, func(next, _ song) { displayed = next })
	}, 320, 200)
	defer checkAndCloseUI(t, tt)
	check := func(title string) {
		t.Helper()
		tt.Frame()
		if displayed.Title != title {
			t.Fatalf("预期 %s，实际 %s", title, displayed.Title)
		}
	}
	check("队列")
	v.songs.Set(&library{Songs: []song{{ID: "a", Title: "曲库"}}})
	check("曲库")
	before := reads
	for i := range 100 {
		p.PositionMs = int64(i * 16)
		p.IsPlaying = !p.IsPlaying
		v.player.Set(p)
		check("曲库")
	}
	if reads != before {
		t.Fatal("播放状态变化导致曲目绑定重复执行")
	}
	p.Song = &song{ID: "a", Title: "播放器"}
	v.player.Set(p)
	check("播放器")
	v.songs.Set(&library{Songs: []song{{ID: "a", Title: "更新"}}})
	check("播放器")
	p.Song = nil
	v.player.Set(p)
	check("更新")
	v.player.Set(state{SongID: "b"})
	check("未知曲目")
	v.player.Set(state{})
	check("")
}

func TestPlaybackClockTextOnlyChangesOnSecond(t *testing.T) {
	position := ui.NewSignal[int64](0)
	var text string
	reads := 0
	tt := ui.NewTester(func() {
		label := playerClockText(position.Get)
		ui.Watch(func() string { reads++; return label() }, func(next, _ string) { text = next })
	}, 320, 200)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	initial := reads
	for ms := int64(1); ms < 1000; ms += 16 {
		position.Set(ms)
		tt.Frame()
	}
	if reads != initial || text != "00:00" {
		t.Fatal("同一秒内重复生成时间文本", reads, text)
	}
	for _, sample := range []struct {
		ms   int64
		want string
	}{{1000, "00:01"}, {60000, "01:00"}, {59999, "00:59"}, {-1, "00:00"}} {
		position.Set(sample.ms)
		tt.Frame()
		if text != sample.want {
			t.Fatalf("%d 毫秒显示 %s", sample.ms, text)
		}
	}
}

func TestPlaybackClockWindowVisibility(t *testing.T) {
	p := state{SongID: "a", PositionMs: 1200, IsPlaying: true}
	v := &screen{player: ui.NewSignalFunc(p, nil)}
	var position func() int64
	tt := ui.NewTester(func() {
		position = v.lyricPosition("a")
	}, 320, 200)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	p.SampledAt = tt.Now()
	v.player.Set(p)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	before := position()
	if before <= p.PositionMs {
		t.Fatal("可见时播放位置未逐帧推进")
	}
	tt.SetWindowHidden(true)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	p.PositionMs, p.SampledAt = 9000, tt.Now()
	v.player.Set(p)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	if position() != before {
		t.Fatal("隐藏后仍在刷新播放位置", before, position())
	}
	tt.SetWindowHidden(false)
	tt.Frame()
	resumed := position()
	if want := p.positionAt(tt.Now()); resumed != want {
		t.Fatal("恢复时未立即对齐最新采样", want, position())
	}
	tt.Advance(200 * time.Millisecond)
	if position() <= resumed {
		t.Fatal("恢复后帧循环未重启")
	}
	tt.SetWindowHidden(true)
	tt.Frame()
	p.PositionMs, p.IsPlaying = 3500, false
	v.player.Set(p)
	tt.Frame()
	tt.SetWindowHidden(false)
	tt.Frame()
	tt.Advance(time.Second)
	if position() != 3500 {
		t.Fatal("隐藏期间暂停后应保持暂停位置", position())
	}
}

func TestPlaybackClockLyricPaintBounds(t *testing.T) {
	position := ui.NewSignal[int64](0)
	active := ui.NewSignal(true)
	base := []lyricWord{{StartTimeMS: 100, EndTimeMS: 400}}
	ruby := []lyricWord{{StartTimeMS: 250, EndTimeMS: 300}, {StartTimeMS: 200, EndTimeMS: 200}}
	var baseUpdates, rubyUpdates int
	var baseMS, rubyMS int64
	tt := ui.NewTester(func() {
		ui.Watch(lyricPaintClock(base, position.Get, active.Get).Get, func(ms, _ int64) { baseUpdates++; baseMS = ms })
		ui.Watch(lyricPaintClock(ruby, position.Get, active.Get).Get, func(ms, _ int64) { rubyUpdates++; rubyMS = ms })
	}, 320, 200)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	check := func(ms int64) {
		t.Helper()
		position.Set(ms)
		tt.Frame()
		if base[0].Progress(baseMS) != base[0].Progress(ms) {
			t.Fatalf("主字进度不匹配 %d", ms)
		}
		for _, word := range ruby {
			if word.Progress(rubyMS) != word.Progress(ms) {
				t.Fatalf("注音进度不匹配 %d", ms)
			}
		}
	}
	before := rubyUpdates
	check(110)
	check(170)
	if rubyUpdates != before {
		t.Fatal("注音起唱前不应跟随主字刷新")
	}
	check(200)
	before = rubyUpdates
	check(249)
	if rubyUpdates != before {
		t.Fatal("零时长注音完成后，音节间停顿不应重复刷新")
	}
	check(250)
	check(275)
	check(300)
	before = rubyUpdates
	check(390)
	check(400)
	if rubyUpdates != before {
		t.Fatal("注音结束后仍随主字刷新")
	}
	before = baseUpdates
	check(900)
	if baseUpdates != before {
		t.Fatal("主字结束后仍刷新")
	}
	check(220)
	active.Set(false)
	tt.Frame()
	before = baseUpdates + rubyUpdates
	position.Set(270)
	tt.Frame()
	if baseUpdates+rubyUpdates != before {
		t.Fatal("非当前行仍随播放进度刷新")
	}
	active.Set(true)
	check(270)
}

func TestPlaybackClockLyricGaps(t *testing.T) {
	words := []lyricWord{
		{StartTimeMS: 600, EndTimeMS: 800},
		{StartTimeMS: 100, EndTimeMS: 400},
		{StartTimeMS: 150, EndTimeMS: 200},
		{StartTimeMS: 350, EndTimeMS: 500},
		{StartTimeMS: 900, EndTimeMS: 900},
	}
	position := ui.NewSignal[int64](0)
	var drawn int64
	updates := 0
	tt := ui.NewTester(func() {
		clock := lyricPaintClock(words, position.Get, func() bool { return true })
		ui.Watch(clock.Get, func(ms, _ int64) { drawn = ms; updates++ })
	}, 320, 200)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	for _, ms := range []int64{100, 220, 380, 450, 500, 520, 599, 600, 701, 800, 840, 900, 550, 530, 300} {
		before := updates
		position.Set(ms)
		tt.Frame()
		for _, word := range words {
			if word.Progress(ms) != word.Progress(drawn) {
				t.Fatalf("播放位置 %d 与绘制位置 %d 的音节进度不一致", ms, drawn)
			}
		}
		switch ms {
		case 520, 599, 840, 530:
			if updates != before {
				t.Errorf("停顿期间仍刷新 %d", ms)
			}
		}
	}
	if words[0].StartTimeMS != 600 {
		t.Fatal("绘制时钟改变了歌词原始顺序")
	}
}

func TestPlaybackClockIsolation(t *testing.T) {
	p := state{SongID: "1", Song: &song{ID: "1", Title: "第一首"}, IsPlaying: true}
	v := &screen{player: ui.NewSignalFunc(p, nil)}
	statusReads, lineReads := 0, 0
	var last playerStatus
	var lineMS, wordMS int64
	tt := ui.NewTester(func() {
		v.bindPlayerStatus()
		position := func() int64 { return v.player.Get().PositionMs }
		lineTime := lyricLineClock([]int64{0, 2000}, position)
		ui.Watch(func() playerStatus { statusReads++; return v.playerStatus() }, func(s, _ playerStatus) { last = s })
		ui.Watch(func() int64 { lineReads++; return lineTime() }, func(ms, _ int64) { lineMS = ms })
		ui.Watch(position, func(ms, _ int64) { wordMS = ms })
	}, 320, 200)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	initialStatus, initialLine := statusReads, lineReads
	for i := 1; i <= 100; i++ {
		track := *p.Song
		p.Song = &track
		p.PositionMs = int64(i * 16)
		p.SampledAt = time.UnixMilli(p.PositionMs)
		v.player.Set(p)
		tt.Frame()
		if wordMS != p.PositionMs {
			t.Fatalf("第 %d 帧逐字进度未更新", i)
		}
	}
	if statusReads != initialStatus || lineReads != initialLine {
		t.Fatalf("同一行内额外计算播放状态 %d 次、行高亮 %d 次", statusReads-initialStatus, lineReads-initialLine)
	}
	p.PositionMs = 2000
	p.IsPlaying = false
	p.ShuffleEnabled = true
	p.Song = &song{ID: "1", Title: "更新标题"}
	v.player.Set(p)
	tt.Frame()
	if lineMS != 2000 || last.IsPlaying || !last.ShuffleEnabled || last.Song.Title != "更新标题" {
		t.Fatal("暂停、随机播放、标题或换行未同步")
	}
	p = state{SongID: "2"}
	v.player.Set(p)
	tt.Frame()
	if lineMS != 0 || last.SongID != "2" || last.HasSong {
		t.Fatal("切歌后仍保留旧行或曲目信息")
	}
}

func TestLyricIntervalsMatchRawTime(t *testing.T) {
	lines := []lyricLine{
		{MS: 100, DurationMS: 600, Accompaniment: []lyricLine{{MS: 180, DurationMS: 90}, {MS: 240}}},
		{MS: 400, DurationMS: 200, RomanizationSyllables: []lyricWord{{StartTimeMS: 450}}},
		{MS: 1000, DurationMS: 100, Syllables: []lyricWord{{StartTimeMS: 1050}}},
	}
	gaps := []lyricInterlude{{startMS: 750, nextMS: 980}}
	ends, maxEnds := lyricLineEnds(lines)
	points := lyricBoundaries(lines, ends, gaps)
	for ms := int64(1200); ms >= 0; ms-- {
		at := lyricIntervalStart(points, ms)
		if activeLine(lines, ms) != activeLine(lines, at) || firstActiveLyricLine(lines, maxEnds, ms) != firstActiveLyricLine(lines, maxEnds, at) || activeLyricInterlude(gaps, ms) != activeLyricInterlude(gaps, at) {
			t.Fatalf("%d 毫秒时焦点或间奏不一致", ms)
		}
		check := func(start, end int64) {
			if (start <= ms && ms < end) != (start <= at && at < end) {
				t.Fatalf("%d 毫秒时声部高亮不一致", ms)
			}
		}
		for i, line := range lines {
			check(line.MS, ends[i])
			for _, voice := range line.Accompaniment {
				check(voice.MS, lyricVoiceEnd(voice, ends[i]))
			}
		}
	}
}
