package main

import (
	"os"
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
			path := makeTaggedSample(t, ffmpeg, tc.ext)
			track := scannedFile{Path: path}
			target := scanTarget{ID: "test", Cache: t.TempDir()}
			if !readLocalHeader(target, &track) || !track.Cover {
				t.Fatal("未直接读出文件头和封面")
			}
			original := scannedFile{Path: path}
			probeLocalTags(t.Context(), probe, ffmpeg, target, &original)
			played, ok := probePlaybackTags(t.Context(), path)
			if !ok || played.Title != original.Title || played.DurationMS != original.DurationMS ||
				played.Quality != original.Quality || played.Lyrics != original.Lyrics || len(played.Cover) == 0 {
				t.Fatal("播放与扫描读取的歌曲信息或封面不一致")
			}
			if track.Title != original.Title || track.Album != original.Album || track.Artist != original.Artist || track.Lyrics != original.Lyrics || track.Cover != original.Cover || track.Quality != original.Quality {
				t.Fatalf("与外部探测不一致 %+v %+v", track, original)
			}
			if !track.Tagged || track.Title != "夜色" || track.Artist != "乐队" || track.Album != "测试专辑" || track.Lyrics != "[00:00.00]第一句" ||
				track.Quality != tc.quality || track.DurationMS < 950 || track.DurationMS > 1100 {
				t.Fatalf("%+v", track)
			}
		})
	}
}

func makeTaggedSample(t testing.TB, ffmpeg, ext string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "测试歌曲."+ext)
	cmd := exec.CommandContext(t.Context(), ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=1",
		"-f", "lavfi", "-i", "color=blue:size=32x32:duration=0.04", "-map", "0:a", "-map", "1:v", "-c:v", "png", "-disposition:v", "attached_pic",
		"-b:a", "320k", "-metadata", "title=夜色", "-metadata", "artist=乐队", "-metadata", "album=测试专辑", "-metadata", "lyrics=[00:00.00]第一句", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	return path
}

func TestLocalHeaderFallback(t *testing.T) {
	for _, tc := range []struct {
		ext  string
		data []byte
	}{
		{"flac", append(flacHeader(3), 0x84, 0, 0, 8, 255, 255, 255, 255, 0, 0, 0, 0)},
		{"flac", append(flacHeader(3), 0x86, 255, 255, 255)},
		{"mp3", []byte("ID3\x04\x00\x00\x7f\x7f\x7f\x7f")},
		{"mp3", []byte("ID3\x03\x00\x00\x00\x00\x00\x0aTIT2\xff\xff\xff\xff\x00\x00")},
	} {
		path := filepath.Join(t.TempDir(), "异常."+tc.ext)
		if err := os.WriteFile(path, tc.data, 0600); err != nil {
			t.Fatal(err)
		}
		before := scannedFile{Path: path}
		got := before
		if readLocalHeader(scanTarget{}, &got) || got != before {
			t.Fatal("异常文件应完整回退", got)
		}
	}
}

func BenchmarkLocalTags(b *testing.B) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		b.Skip("未安装 ffmpeg")
	}
	probe, err := exec.LookPath("ffprobe")
	if err != nil {
		b.Skip("未安装 ffprobe")
	}
	for _, ext := range []string{"flac", "mp3"} {
		path := makeTaggedSample(b, ffmpeg, ext)
		target := scanTarget{ID: "test", Cache: b.TempDir()}
		for _, tc := range []struct {
			name string
			fast bool
		}{{"外部探测", false}, {"文件头", true}} {
			b.Run(ext+"/"+tc.name, func(b *testing.B) {
				for b.Loop() {
					track := scannedFile{Path: path}
					if tc.fast {
						readLocalTags(b.Context(), probe, ffmpeg, target, &track)
					} else {
						probeLocalTags(b.Context(), probe, ffmpeg, target, &track)
					}
					if !track.Tagged || !track.Cover {
						b.Fatal("未读到标签或封面")
					}
				}
			})
		}
	}
}
