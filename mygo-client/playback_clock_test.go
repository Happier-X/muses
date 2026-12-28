package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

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
