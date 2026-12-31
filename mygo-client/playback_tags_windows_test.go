package main

import (
	"database/sql"
	"os/exec"
	"path/filepath"
	"testing"
)

func basePlaybackSongRow() songRow {
	return songRow{ID: "s", SourceID: "l", SourceType: "LOCAL", Path: `C:\Music\夜曲.flac`,
		Title: "旧标题", DurationMs: 1000, DurationSec: 1}
}

func TestApplyPlaybackTagsMergesFileTags(t *testing.T) {
	old := basePlaybackSongRow()
	tags := playbackTags{Title: "新标题", Artist: "新歌手", Album: "新专辑", Lyrics: "新歌词", Quality: "SQ", DurationMS: 211000}
	got := applyPlaybackTags(old, tags, "file:///C:/covers/x.jpg")
	if got == nil {
		t.Fatal("应生成更新")
	}
	if got.Title != "新标题" || got.Artist.String != "新歌手" || got.AlbumTitle.String != "新专辑" ||
		got.Lyrics.String != "新歌词" || got.LyricsSource.String != "embedded" ||
		got.CoverURI.String != "file:///C:/covers/x.jpg" || got.DurationMs != 211000 || got.DurationSec != 211 ||
		got.TagsVersion != 1 || got.AudioQuality.String != "SQ" {
		t.Fatalf("字段合并不正确：%+v", got)
	}
}

func TestApplyPlaybackTagsProtectsScrapedFields(t *testing.T) {
	old := basePlaybackSongRow()
	old.Title, old.Artist = "刮削标题", sql.NullString{String: "刮削歌手", Valid: true}
	old.AlbumTitle = sql.NullString{String: "刮削专辑", Valid: true}
	old.CoverURI = sql.NullString{String: "file:///C:/old.jpg", Valid: true}
	old.Lyrics = sql.NullString{String: "旧歌词", Valid: true}
	old.LyricsFormat = sql.NullString{String: "lrc", Valid: true}
	old.LyricsSource = sql.NullString{String: "scrape", Valid: true}
	old.MetaTitle = sql.NullString{String: "scrape", Valid: true}
	old.MetaArtist = sql.NullString{String: "scrape", Valid: true}
	old.MetaAlbum = sql.NullString{String: "scrape", Valid: true}
	old.MetaCover = sql.NullString{String: "scrape", Valid: true}
	tags := playbackTags{Title: "文件标题", Artist: "文件歌手", Album: "文件专辑", DurationMS: 5000}
	got := applyPlaybackTags(old, tags, "file:///C:/new.jpg")
	if got == nil {
		t.Fatal("应更新非保护字段")
	}
	if got.Title != "刮削标题" || got.Artist.String != "刮削歌手" || got.AlbumTitle.String != "刮削专辑" ||
		got.CoverURI.String != "file:///C:/old.jpg" || got.Lyrics.String != "旧歌词" ||
		got.LyricsFormat.String != "lrc" || got.LyricsSource.String != "scrape" || got.DurationMs != 5000 {
		t.Fatalf("刮削字段未受保护：%+v", got)
	}
	if got.MetaTitle.String != "scrape" || got.MetaCover.String != "scrape" {
		t.Fatalf("字段来源标记丢失：%+v", got)
	}
}

func TestApplyPlaybackTagsFallsBackToFilenameAndKeepsLyrics(t *testing.T) {
	old := basePlaybackSongRow()
	old.Path = `C:\Music\夜曲%20Live+甲%2B乙.flac?download=1`
	old.Title = "旧歌"
	old.Lyrics = sql.NullString{String: "旧歌词", Valid: true}
	old.LyricsFormat = sql.NullString{String: "lrc", Valid: true}
	old.CoverURI = sql.NullString{String: "file:///C:/old.jpg", Valid: true}
	old.TagsVersion = 1
	got := applyPlaybackTags(old, playbackTags{}, "")
	if got == nil || got.Title != "夜曲 Live+甲+乙" || got.Lyrics.String != "旧歌词" ||
		got.LyricsFormat.String != "lrc" || got.CoverURI.String != "file:///C:/old.jpg" {
		t.Fatalf("回退或歌词保护不正确：%+v", got)
	}
}

func TestApplyPlaybackTagsSkipsUnchangedSong(t *testing.T) {
	old := basePlaybackSongRow()
	old.Title, old.Artist = "歌", sql.NullString{String: "手", Valid: true}
	old.AlbumTitle = sql.NullString{String: "辑", Valid: true}
	old.Lyrics = sql.NullString{String: "词", Valid: true}
	old.LyricsFormat = sql.NullString{String: "lrc", Valid: true}
	old.LyricsSource = sql.NullString{String: "embedded", Valid: true}
	old.CoverURI = sql.NullString{String: "file:///C:/c.jpg", Valid: true}
	old.TagsVersion = 1
	old.AudioQuality = sql.NullString{String: "SQ", Valid: true}
	tags := playbackTags{Title: "歌", Artist: "手", Album: "辑", Lyrics: "词", Quality: "SQ", DurationMS: 1000}
	if got := applyPlaybackTags(old, tags, "file:///C:/c.jpg"); got != nil {
		t.Fatalf("未变化不应写回：%+v", got)
	}
	tags.Lyrics = ""
	if got := applyPlaybackTags(old, tags, ""); got == nil || got.Lyrics.Valid || got.LyricsFormat.Valid || got.LyricsSource.Valid {
		t.Fatalf("已移除的内嵌歌词应连同格式和来源一起清除：%+v", got)
	}
}

func TestSongFromRowQualityAndCover(t *testing.T) {
	row := basePlaybackSongRow()
	row.CoverURI = sql.NullString{String: " ", Valid: true}
	row.Path = `C:\Music\a.FLAC`
	if track := songFromRow(row); track.HasCover || track.QualityLabel != "FLAC" || track.Title != "旧标题" {
		t.Fatal(track)
	}
	row.SourceType = "ONLINE"
	row.AudioQuality = sql.NullString{String: "SQ", Valid: true}
	if track := songFromRow(row); track.QualityLabel != "" {
		t.Fatal(track)
	}
}

func TestLoadPlaybackTagsWithFFmpeg(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("缺少 ffmpeg")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("缺少 ffprobe")
	}
	db, _ := testRoomLibrary(t)
	ctx := t.Context()
	dir := t.TempDir()
	file := filepath.Join(dir, "带标签.flac")
	command := exec.CommandContext(ctx, ffmpeg, "-v", "error", "-y", "-f", "lavfi", "-i", "sine=frequency=440:duration=1",
		"-metadata", "title=文件标题", "-metadata", "artist=文件歌手", "-metadata", "album=文件专辑",
		"-metadata", "lyrics=文件歌词", file)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("生成测试音频失败：%v %s", err, output)
	}
	if _, err := db.Exec(`INSERT INTO songs(id,sourceId,sourceType,path,title,durationMs,durationSec,tagsVersion,missing)
 VALUES('t','l','LOCAL',?,'占位',0,0,0,0)`, file); err != nil {
		t.Fatal(err)
	}
	track, err := loadPlaybackTags(ctx, "t", nil)
	if err != nil || track == nil {
		t.Fatal(track, err)
	}
	if track.ID != "t" || track.Title != "文件标题" || track.Artist != "文件歌手" || track.Album != "文件专辑" ||
		track.DurationMs < 900 || track.HasCover || track.QualityLabel == "" {
		t.Fatalf("标签回写结果不正确：%+v", track)
	}
	var title, lyrics, lyricsSource, albumTitle, artist string
	var tagsVersion int
	if err := db.QueryRow("SELECT title,artist,albumTitle,lyrics,lyricsSource,tagsVersion FROM songs WHERE id='t'").
		Scan(&title, &artist, &albumTitle, &lyrics, &lyricsSource, &tagsVersion); err != nil {
		t.Fatal(err)
	}
	if title != "文件标题" || artist != "文件歌手" || albumTitle != "文件专辑" || lyrics != "文件歌词" ||
		lyricsSource != "embedded" || tagsVersion != 1 {
		t.Fatal(title, artist, albumTitle, lyrics, lyricsSource, tagsVersion)
	}
	var albumCount int
	if err := db.QueryRow("SELECT songCount FROM albums WHERE id='album:文件专辑'").Scan(&albumCount); err != nil || albumCount != 1 {
		t.Fatal(albumCount, err)
	}
	if again, err := loadPlaybackTags(ctx, "t", nil); err != nil || again != nil {
		t.Fatalf("重复刷新不应再写回：%+v %v", again, err)
	}
}
