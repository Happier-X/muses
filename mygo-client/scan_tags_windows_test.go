package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAndroidScanMetadata(t *testing.T) {
	data := `{"file":"/Music/音频.flac","path":"content://media/external/audio/media/17","metadata":{
		"fields":{"tit2":"  标题  ","artist":"主唱","albumartist":"组合","©alb":"专辑","lyrics":"普通说明","uslt":"<ttml:tt xmlns:ttml=\"urn:test\">歌词</ttml:tt>"},
		"lossless":true,"bits":24,"sampleRate":96000},"coverUri":"file:///cache/art.jpg","durationMs":6512}`
	rows, err := decodeMediaRows(t.Context(), strings.NewReader(data), "s", 1)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	row := rows[0]
	if row.Title != "标题" || row.Artist.String != "主唱" || row.AlbumTitle.String != "专辑" || row.AudioQuality.String != "Hi-Res" ||
		row.LyricsSource.String != "embedded" || !strings.Contains(row.Lyrics.String, "<ttml:tt") || row.CoverURI.String != "file:///cache/art.jpg" || row.TagsVersion != songTagsVersion {
		t.Fatal(row)
	}
}

func TestScanLyricFallback(t *testing.T) {
	meta := scanMetadata{Fields: map[string]string{"lyrics": "纯文本", "description": "普通说明", "tpe2": "歌手"}}
	_, artist, _, text := meta.tags(false)
	if artist != "歌手" || text != "" {
		t.Fatal(artist, text)
	}
	_, _, _, text = meta.tags(true)
	if text != "纯文本" {
		t.Fatal(text)
	}
	meta.Fields["description"] = "[00:01.00]第一行"
	_, _, _, text = meta.tags(false)
	if text != "[00:01.00]第一行" {
		t.Fatal(text)
	}
}

func TestScanTaggedAudioSamples(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("没有安装 ffmpeg")
	}
	probe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("没有安装 ffprobe")
	}
	for _, tc := range []struct{ ext, quality string }{{"mp3", "HQ"}, {"flac", "SQ"}} {
		t.Run(tc.ext, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "测试歌曲."+tc.ext)
			cmd := exec.CommandContext(t.Context(), ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=1",
				"-b:a", "320k", "-metadata", "title=夜色", "-metadata", "artist=乐队", "-metadata", "album=测试专辑", "-metadata", "lyrics=[00:00.00]第一句", path)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatal(err, string(out))
			}
			track := scannedFile{Path: path}
			readLocalTags(t.Context(), probe, "", scanTarget{}, &track)
			if !track.Tagged || track.Title != "夜色" || track.Artist != "乐队" || track.Album != "测试专辑" || track.Lyrics != "[00:00.00]第一句" ||
				track.Quality != tc.quality || track.DurationMS < 950 || track.DurationMS > 1100 {
				t.Fatalf("%+v", track)
			}
		})
	}
}
