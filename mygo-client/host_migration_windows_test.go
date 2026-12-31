package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"muses/mygo-client/internal/contract"
)

func TestCommitDownload(t *testing.T) {
	ctx, path := t.Context(), filepath.Join(t.TempDir(), "downloads.db")
	track := contract.DownloadTrack{Id: "online", Title: "歌", Artist: new("歌手"), DurationMs: 211900, Lyrics: new("原始歌词")}
	target := contract.DownloadTarget{Kind: "LOCAL", SourceId: new("folder")}
	saved := contract.SavedDownload{Location: "content://audio/3", PhysicalPath: new("/music/track.flac")}
	q := repositoryRequest{Cmd: "commitDownload", Track: &track, Target: &target, Receipt: &saved, Lyrics: new("文件歌词")}
	commit := func(want bool) {
		t.Helper()
		data, _ := json.Marshal(q)
		got := repositoryReply(ctx, path, data)
		if string(got) != fmt.Sprintf(`{"value":%t}`, want) {
			t.Fatalf("写入结果异常 %s", got)
		}
	}
	read := func(key string) contract.Song {
		t.Helper()
		id := fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
		s, err := (repositoryRequest{Cmd: "song", ID: id}).execute(ctx, path)
		if err != nil || s == nil {
			t.Fatal(err, s)
		}
		return s.(contract.Song)
	}
	commit(true)
	s := read("folder|/music/track.flac")
	if s.SourceType != "LOCAL" || s.Path != saved.Location || s.DurationSec != 211 || *s.Lyrics != "文件歌词" || *s.Artist != "歌手" {
		t.Fatal(s)
	}
	saved.SkippedExisting = true
	track.Title = "跳过写入"
	commit(false)
	if read("folder|/music/track.flac").Title != "歌" {
		t.Fatal("跳过已有文件时不应覆盖曲库")
	}
	saved = contract.SavedDownload{Location: "https://example.org/a.flac"}
	target = contract.DownloadTarget{Kind: "WEBDAV", SourceId: new("remote")}
	q.Lyrics = nil
	commit(true)
	if dav := read("remote|" + saved.Location); dav.SourceType != "WEBDAV" || dav.Lyrics != nil {
		t.Fatal(dav)
	}
	target.Kind = "DEVICE"
	commit(false)
	target = contract.DownloadTarget{Kind: "LOCAL"}
	commit(false)
}

// 与宿主单次请求的 128 首上限一致。对照组和投影组使用相同的库、歌词和编码方式。
func BenchmarkScrapeQueueRead(b *testing.B) {
	ctx, path := b.Context(), filepath.Join(b.TempDir(), "library.db")
	if err := ensureLibraryDatabase(ctx, path); err != nil {
		b.Fatal(err)
	}
	ids := make([]string, 128)
	lyrics := strings.Repeat("[00:01.00]text  ", 512)
	if err := withLibraryFile(ctx, path, true, func(tx *sql.Tx) error {
		for i := range ids {
			id := fmt.Sprint(i)
			ids[i] = id
			s := contract.Song{Id: id, SourceId: "library", SourceType: "LOCAL", Title: "测试歌曲" + id, Path: "/music/" + id + ".mp3", Artist: new("歌手"), Lyrics: &lyrics}
			if err := upsertSong(ctx, tx, libraryRow(s)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	for _, cmd := range []string{"songs", "scrapeSongs"} {
		b.Run(cmd, func(b *testing.B) {
			req, _ := json.Marshal(repositoryRequest{Cmd: cmd, IDs: ids})
			var size int
			sample := repositoryReply(ctx, path, req)
			var check struct{ Value []contract.Song }
			if json.Unmarshal(sample, &check) != nil || len(check.Value) != len(ids) || (check.Value[0].Lyrics == nil) != (cmd == "scrapeSongs") {
				b.Fatal("返回歌曲字段不正确")
			}
			b.ReportAllocs()
			for b.Loop() {
				size = len(repositoryReply(ctx, path, req))
			}
			b.ReportMetric(float64(size), "bytes/reply")
		})
	}
}

func TestCommitUploadedMetadata(t *testing.T) {
	ctx, path := t.Context(), filepath.Join(t.TempDir(), "upload.db")
	song := contract.Song{Id: "track", SourceId: "dav", SourceType: "WEBDAV", Path: "/music/track.flac", Title: "旧标题", Lyrics: new("旧歌词"), LyricsFormat: new(contract.LyricsFormatLrc)}
	run := func(q repositoryRequest) any {
		t.Helper()
		v, err := q.execute(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	run(repositoryRequest{Cmd: "saveSong", Song: &song})
	read := func() contract.Song { return run(repositoryRequest{Cmd: "song", ID: song.Id}).(contract.Song) }
	pending := &contract.PendingScrapeMetadata{Title: new("新标题"), LyricsFormat: new("ttml")}
	req := repositoryRequest{Cmd: "commitUpload", ID: song.Id, SourceID: "other", Pending: pending}
	if run(req).(*string) != nil || read().Title != song.Title {
		t.Fatal("错误音源不能写回")
	}
	req.SourceID = song.SourceId
	if got := run(req).(*string); got == nil || *got != song.Path {
		t.Fatal("未返回待失效的路径")
	}
	s := read()
	if s.Title != "新标题" || *s.MetaSources.Title != "EMBEDDED" || *s.LyricsFormat != "LRC" || *s.Lyrics != "旧歌词" {
		t.Fatal("补传覆盖了未修改的歌词")
	}
	pending.Lyrics = new("内嵌歌词")
	run(req)
	s = read()
	if *s.Lyrics != "内嵌歌词" || *s.LyricsSource != "EMBEDDED" || *s.LyricsFormat != "TTML" {
		t.Fatal("补传未同步歌词来源")
	}
	pending.LyricsFormat = nil
	run(req)
	if read().LyricsFormat != nil {
		t.Fatal("残留原格式")
	}
	run(repositoryRequest{Cmd: "removeSongs", ID: song.SourceId})
	if run(req).(*string) != nil {
		t.Fatal("补传恢复了已删除的歌曲")
	}
}

func TestCommitWritten(t *testing.T) {
	ctx, path := t.Context(), filepath.Join(t.TempDir(), "library.db")
	run := func(q repositoryRequest) any {
		t.Helper()
		v, err := q.execute(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	song := contract.Song{Id: "a", SourceType: "LOCAL", SourceId: "s", Path: "/a", Title: "旧", Artist: new("原歌手"), Lyrics: new(strings.Repeat("旧歌词", 8192)), AudioQuality: new("SQ"), MetaSources: &contract.MetaSources{Artist: new(contract.MetaFieldSourceManual)}}
	run(repositoryRequest{Cmd: "saveSong", Song: &song})
	patch := repositoryRequest{Cmd: "commitWritten", ID: "a", SourceID: "s", Path: "/a", Changes: &contract.ScrapeChanges{Title: new("新"), CoverRemoteUrl: new("https://example.org/cover")}}
	if run(patch) != true {
		t.Fatal("未写入")
	}
	read := func() contract.Song { return run(repositoryRequest{Cmd: "song", ID: "a"}).(contract.Song) }
	s := read()
	if s.Title != "新" || *s.Lyrics != *song.Lyrics || *s.Artist != "原歌手" || *s.AudioQuality != "SQ" || *s.MetaSources.Artist != "MANUAL" || *s.MetaSources.Cover != "SCRAPE" || *s.MetaSources.Title != "EMBEDDED" || *s.CoverUri != *patch.Changes.CoverRemoteUrl {
		t.Fatal("写回误改原字段或来源")
	}
	patch.Changes = &contract.ScrapeChanges{Lyrics: new(""), LyricsFormat: new(contract.LyricsFormatLrc), CoverUri: new("")}
	patch.Written = true
	if run(patch) != true {
		t.Fatal("未清除")
	}
	s = read()
	if *s.Lyrics != "" || *s.LyricsFormat != "LRC" || *s.LyricsSource != "EMBEDDED" || s.CoverUri != nil || *s.MetaSources.Cover != "EMBEDDED" {
		t.Fatal("未正确处理空标签")
	}
	patch.Path = "/旧位置"
	patch.Changes.Title = new("错写")
	if run(patch) != false || read().Title != "新" {
		t.Fatal("文件已移动仍写回")
	}
	run(repositoryRequest{Cmd: "removeSongs", ID: "s"})
	patch.Path = "/a"
	if run(patch) != false || run(repositoryRequest{Cmd: "song", ID: "a"}) != nil {
		t.Fatal("写回恢复了已删除歌曲")
	}
}

// 经安卓宿主共用的请求入口验证，避免只覆盖桌面专用调度器。
func TestCatalogDownloadAudio(t *testing.T) {
	part := downloadAudioFixture(t)
	send := func(body string) []byte { return catalogDispatch(t.Context(), []byte(body), nil) }
	flac := append(flacHeader(120), 0xff, 0xf8)
	flac[4] = 128
	binary.BigEndian.PutUint64(flac[18:], 96000<<44|23<<36|120*96000)
	mp3 := make([]byte, 16000)
	copy(mp3, []byte{255, 251, 144, 0})
	copy(mp3[36:], "Xing")
	mp3[43] = 1
	mp3[47] = 38
	for ext, audio := range map[string][]byte{"flac": flac, "mp3": mp3} {
		if err := os.WriteFile(part, audio, 0600); err != nil {
			t.Fatal(err)
		}
		reply := send(`{"op":"downloadQueue","cmd":"inspect","id":"test-audio","name":"audio.part"}`)
		var inspected struct{ Value contract.DownloadInspection }
		if json.Unmarshal(reply, &inspected) != nil || inspected.Value.Quality == nil || inspected.Value.Quality.Codec != ext || inspected.Value.DurationMs == nil || *inspected.Value.DurationMs <= 0 {
			t.Fatal(string(reply))
		}
		reply = send(fmt.Sprintf(`{"op":"downloadTags","cmd":"remote","id":"test-audio","name":"out.%s","changes":{"title":"新标题"},"urls":[]}`, ext))
		var result struct{ Value contract.DownloadEmbedResult }
		tagged, err := os.ReadFile(filepath.Join(filepath.Dir(part), "out."+ext))
		if err != nil || json.Unmarshal(reply, &result) != nil || result.Value.Hash != fmt.Sprintf("%x", sha256.Sum256(tagged)) || result.Value.Cover || !bytes.Contains(tagged, []byte("新标题")) {
			t.Fatal(ext, string(reply), err)
		}
		if raw, err := os.ReadFile(part); err != nil || !bytes.Equal(audio, raw) {
			t.Fatal("标签修改破坏下载分片")
		}
	}
	if got := send(`{"op":"downloadCache","cmd":"cacheStage","id":"../test-audio","name":"out.mp3"}`); !bytes.Contains(got, []byte("error")) {
		t.Fatal(string(got))
	}
}
