package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"muses/mygo-client/internal/contract"
)

func TestPlaybackTagTransaction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "music.db")
	run := func(q repositoryRequest) any {
		t.Helper()
		value, err := q.execute(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	song := contract.Song{Id: "s1", SourceId: "src-1", Path: "https://nas/music/夜曲.mp3", Title: "夜曲", SourceType: "WEBDAV", Lyrics: new("旧歌词"), LyricsFormat: new(contract.LyricsFormatLrc), MetaSources: &contract.MetaSources{Cover: new(contract.MetaFieldSourceManual)}}
	run(repositoryRequest{Cmd: "saveSong", Song: &song})
	info := run(repositoryRequest{Cmd: "playbackInfo", ID: song.Id}).(contract.Song)
	if info.Lyrics != nil || info.LyricsFormat != nil || info.Path != song.Path || *info.MetaSources.Cover != "MANUAL" {
		t.Fatal(info)
	}
	q := repositoryRequest{Cmd: "commitPlaybackTags", ID: song.Id, SourceID: song.SourceId, Path: song.Path}
	if run(q) != false {
		t.Fatal("空标签快照不应写库")
	}
	q.Tags = &contract.PlaybackTags{Title: new("夜曲"), Artist: new("周杰伦"), Album: new("十一月的萧邦"), DurationMs: 211000, Lyrics: new("旧歌词")}
	if run(q) != true || run(q) != false {
		t.Fatal("重复快照应跳过写入")
	}
	read := func() contract.Song { return run(repositoryRequest{Cmd: "song", ID: song.Id}).(contract.Song) }
	got := read()
	if *got.Artist != "周杰伦" || *got.Album != "十一月的萧邦" || got.DurationMs != 211000 || got.DurationSec != 211 || got.TagsVersion != songTagsVersion || *got.LyricsFormat != "LRC" {
		t.Fatal(got)
	}
	q.Tags = &contract.PlaybackTags{Title: new("文件标题"), Artist: new("文件歌手"), AudioQuality: new("SQ")}
	if run(q) != true || run(q) != false {
		t.Fatal("版本已齐时仍需刷新文件标签")
	}
	got = read()
	if got.Title != "文件标题" || *got.Artist != "文件歌手" || *got.AudioQuality != "SQ" || got.Lyrics != nil || got.LyricsFormat != nil || got.DurationMs != 211000 {
		t.Fatal(got)
	}
	q.Tags.Title = new("错写")
	stale := q
	stale.Path = "旧位置"
	if run(stale) != false || read().Title != got.Title {
		t.Fatal("文件已移动仍写入")
	}
	run(repositoryRequest{Cmd: "removeSongs", ID: song.SourceId})
	if run(q) != false || run(repositoryRequest{Cmd: "playbackInfo", ID: song.Id}) != nil {
		t.Fatal("已删除曲目被恢复")
	}
}

func BenchmarkPlaybackInfo(b *testing.B) {
	ctx, path := b.Context(), filepath.Join(b.TempDir(), "music.db")
	song := contract.Song{Id: "s", SourceType: "LOCAL", SourceId: "l", Path: "/a.flac", Title: "测试", Lyrics: new(strings.Repeat("[00:01.00]text  ", 4096))}
	if _, err := (repositoryRequest{Cmd: "saveSong", Song: &song}).execute(ctx, path); err != nil {
		b.Fatal(err)
	}
	for _, cmd := range []string{"song", "playbackInfo"} {
		b.Run(cmd, func(b *testing.B) {
			req, _ := json.Marshal(repositoryRequest{Cmd: cmd, ID: song.Id})
			var sample struct{ Value contract.Song }
			if json.Unmarshal(repositoryReply(ctx, path, req), &sample) != nil || sample.Value.Id != song.Id || (sample.Value.Lyrics == nil) != (cmd == "playbackInfo") {
				b.Fatal("读取投影错误")
			}
			var size int
			b.ReportAllocs()
			for b.Loop() {
				size = len(repositoryReply(ctx, path, req))
			}
			b.ReportMetric(float64(size), "bytes/reply")
		})
	}
}
