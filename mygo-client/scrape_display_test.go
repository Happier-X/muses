package main

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
)

func TestReviewRecordings(t *testing.T) {
	base := singleReviewText{Title: "歌名", Artist: "歌手", Album: "专辑", DurationSec: 180}
	for _, v := range []string{"歌手甲", "歌手、乙", "", "  "} {
		other := base
		other.Artist = v
		if len(groupTextCandidates([]singleReviewText{base, other})) != 2 {
			t.Fatal(v)
		}
	}
	for _, v := range []string{"", "歌名 (Live)", "歌名 2020 Remaster", "歌名 现场 东京"} {
		other := base
		other.Title = v
		if len(groupTextCandidates([]singleReviewText{base, other})) != 2 {
			t.Fatal(v)
		}
	}
	for _, d := range []float64{0, -1, math.NaN(), math.Inf(1), 190} {
		other := base
		other.DurationSec = d
		if len(groupTextCandidates([]singleReviewText{base, other})) != 2 {
			t.Fatal(d)
		}
	}
	a, b, c := base, base, base
	b.DurationSec = 183
	c.DurationSec = 186
	groups := groupTextCandidates([]singleReviewText{a, b, c, a})
	if len(groups) != 2 || !slices.Equal(groups[0].Indices, []int{0, 1, 3}) {
		t.Fatal(groups)
	}
	a.VersionInfo = "Live at Wembley"
	b.VersionInfo = "Live at Tokyo"
	if len(groupTextCandidates([]singleReviewText{a, b})) != 2 {
		t.Fatal("不同现场被合并")
	}
	a, b, c = base, base, base
	a.RecordingID = "musicbrainz:甲"
	c.RecordingID = "musicbrainz:乙"
	groups = groupTextCandidates([]singleReviewText{a, b, c})
	if len(groups) != 2 || !slices.Equal(groups[0].Indices, []int{0, 1}) {
		t.Fatal(groups)
	}
	b.RecordingID = a.RecordingID
	b.DurationSec = 0
	if len(groupTextCandidates([]singleReviewText{a, b})) != 1 {
		t.Fatal("同一录音缺失时长")
	}
	b.Artist = "另一个人"
	if len(groupTextCandidates([]singleReviewText{a, b})) != 2 {
		t.Fatal("录音编号覆盖了歌手冲突")
	}
	a, b, c = base, base, base
	a.ReleaseID = "mb:甲"
	c.ReleaseID = "mb:乙"
	other := base
	other.Album = ""
	groups = groupTextCandidates([]singleReviewText{a, b, c, other, other})
	if len(groups) != 1 || len(groups[0].Releases) != 4 || !slices.Equal(groups[0].Releases[0].Indices, []int{0, 1}) {
		t.Fatal(groups)
	}
	a, b = base, base
	a.Title = "ＡＢＣ！"
	b.Title = "abc"
	b.Album = "第二版"
	if groups = groupTextCandidates([]singleReviewText{a, b}); len(groups) != 1 || len(groups[0].Releases) != 2 {
		t.Fatal(groups)
	}
}

func TestReviewPresentation(t *testing.T) {
	var state singleReviewState
	err := json.Unmarshal([]byte(`{"stage":"review","metadataKeys":["all","lrcapi"],"lyricsKeys":["qrc","new"],"metadataSource":"lrcapi","lyricsSource":"lrclib","candidateMetadata":"wy","candidateLyrics":"tx","diagnosticMetadata":"all","diagnosticLyrics":"kg","diagnostics":{"rows":[{"source":"mg"}]},"text":[{"title":"歌","artist":"甲","source":"wy","durationSec":180.5},{"title":"歌","artist":"甲","source":"tx","durationSec":181}],"covers":[{"source":"itunes"}],"lyrics":[{"source":"amll"}],"fieldSources":[{"index":0,"source":"tx"},{"index":-1,"source":"手动编辑"}]}`), &state)
	if err != nil {
		t.Fatal(err)
	}
	if state.MetadataLabel != "LrcApi（仅封面）" || state.LyricsLabel != "LRCLIB" || state.LyricsOptions[1].Label != "new" || state.Diagnostics.Rows[0].Source != "咪咕" || state.Diagnostics.Sources != "全部来源 / 酷狗" {
		t.Fatal(state)
	}
	if len(state.TextGroups) != 1 || state.Text[0].DurationLabel != "时长 3:00" || state.Text[1].Source != "QQ 音乐" || state.Covers[0].Source != "iTunes" || state.Lyrics[0].Source != "AMLL DB" || state.FieldSources[1].Source != "手动编辑" {
		t.Fatal(state)
	}
	err = json.Unmarshal([]byte(`{"stage":"empty","metadataKeys":[],"failedSources":["wy","tx","kw"],"failures":[{"source":"wy","reason":"请求过于频繁","httpStatus":429},{"source":"wy","reason":"请求过于频繁","httpStatus":429},{"source":"tx","reason":"请求过于频繁","httpStatus":429}]}`), &state)
	if err != nil || state.FailedSourceCount != 3 || len(state.SourceFailures) != 2 || state.Error != "网易云、QQ 音乐：请求过于频繁（HTTP 429）\n酷我：请求失败，请稍后重试" {
		t.Fatal(state, err)
	}
	if err = json.Unmarshal([]byte(`{"stage":"empty","metadataKeys":[],"emptyReason":"未找到候选"}`), &state); err != nil || state.Error != "" || len(state.SourceFailures) != 0 {
		t.Fatal(state, err)
	}
}

func TestScrapeWriteResults(t *testing.T) {
	var batch scrapeSnapshot
	err := json.Unmarshal([]byte(`{"stage":"result","pendingUndo":{"songCount":3,"unconfirmedCount":1},"results":[{"status":"success","detail":"忽略"},{"status":"success","coverSkipped":true},{"status":"file-failed","detail":"文件写入失败"},{"status":"failed"}]}`), &batch)
	if err != nil || !strings.Contains(batch.PendingUndo.Summary, "1 首写入状态未确认") || batch.Summary != "成功 2 · 文件未保存 1 · 失败 1\n其中 1 首封面未写入文件，文字信息已保存，可稍后重新刮削封面" {
		t.Fatal(batch, err)
	}
	if batch.Results[0].Detail != "" || !strings.Contains(batch.Results[1].Detail, "封面未写入") || batch.Results[2].Detail != "文件写入失败" || batch.Results[3].Detail != "请检查文件写入权限或网络连接" {
		t.Fatal(batch.Results)
	}
	if err = json.Unmarshal([]byte(`{"stage":"result","pendingUndo":{"songCount":2},"results":[{"status":"success"}]}`), &batch); err != nil || batch.PendingUndo.Summary != "上次写回 2 首可恢复标签" || batch.Summary != "成功 1 · 文件未保存 0 · 失败 0" {
		t.Fatal(batch, err)
	}
	var single singleReviewState
	for _, skip := range []bool{false, true} {
		raw, _ := json.Marshal(map[string]any{"stage": "success", "coverSkipped": skip})
		if err = json.Unmarshal(raw, &single); err != nil || single.Message == "" || strings.Contains(single.Message, "封面未写入") != skip {
			t.Fatal(single, err)
		}
	}
}
