package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

func writePersonal(t testing.TB, values map[string]any) {
	t.Helper()
	dir := appDataDirectory()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	field := func(tag byte, s string) string { return string(binary.AppendUvarint([]byte{tag}, uint64(len(s)))) + s }
	var raw string
	for key, v := range values {
		var encoded string
		switch value := v.(type) {
		case bool:
			encoded = "\x08\x00"
			if value {
				encoded = "\x08\x01"
			}
		case int:
			encoded = string(binary.AppendUvarint([]byte{32}, uint64(value)))
		case string:
			encoded = field(42, value)
		default:
			t.Fatal(key)
		}
		raw += field(10, field(10, key)+field(18, encoded))
	}
	if err := os.WriteFile(filepath.Join(dir, "muses_settings.preferences_pb"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestPlaybackSettingsAndLegacyQueueWithoutEngine(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	old := ensureEngineFn
	t.Cleanup(func() { ensureEngineFn = old })
	ensureEngineFn = func(context.Context) error { t.Fatal("恢复本地会话不应启动引擎"); return nil }
	seedPlaybackSongs(t, "a", "b")
	var prefs playbackSettings
	if err := readPlaybackSettings(t.Context(), &prefs); err != nil || prefs.Quality != "320k" || !prefs.Translation || !prefs.Romanization || !prefs.CoverContentColor || prefs.DesktopFontSize != 22 || len(prefs.Qualities) != 9 {
		t.Fatal(prefs, err)
	}
	writePersonal(t, map[string]any{
		"online_preferred_quality": "hires", "mini_player_lyrics_enabled": true, "desktop_lyrics_font_size": 55, "desktop_lyrics_color": 0xff112233, "lyric_translation_enabled": false, "audio_focus_enabled": true,
		"playback_config":   `{"shuffleEnabled":"true","repeatMode":"one"}`,
		"playback_snapshot": `{"items":[{"songId":"b"},{"songId":"a"}],"originalOrder":[{"songId":"a"},{"songId":"b"}],"shuffleOrder":[{"songId":"b"},{"songId":"a"}],"currentIndex":"1","positionMs":"245"}`,
	})
	if err := readPlaybackSettings(t.Context(), &prefs); err != nil || prefs.Quality != "hires" || !prefs.MiniLyrics || prefs.Translation || prefs.AudioFocus || prefs.DesktopFontSize != 40 || prefs.DesktopColor != 0xff112233 {
		t.Fatal(prefs, err)
	}
	playback := newPlayback(nil)
	defer playback.finish()
	playback.restoreSession(t.Context())
	if playback.current.SongID != "a" || playback.current.PositionMs != 245 || playback.current.RepeatMode != "one" || !playback.current.ShuffleEnabled || !slices.Equal(playback.original, []string{"a", "b"}) || !slices.Equal(playback.queue, []string{"b", "a"}) {
		t.Fatal(playback.current)
	}
}

func TestPersonalDataContract(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	ctx := t.Context()
	values := map[string]any{
		"recent_plays":           `{"entries":[{"songId":"s","title":"回声","subtitle":"甲","coverUri":"封面","playedAt":"4102444800000"},{"songId":"s","title":"旧","playedAt":4102444700000},{"songId":"过期","title":"旧","playedAt":1},{"songId":"非法","playedAt":"无效"}]}`,
		"play_stats":             `{"totalListenMs":"1200","totalPlayCount":"1","days":{"2026-12-01":{"listenMs":"1200","playCount":"1"}},"songs":{"s":{"title":"回声","subtitle":"甲","coverUri":"封面","playCount":"1"}}}`,
		"sync_remote_play_stats": `{"其他设备":{"days":{"2026-12-01":{"listenMs":700}},"totalListenMs":700}}`,
	}
	writePersonal(t, values)
	rev, entries, err := loadRecent(ctx, "")
	if err != nil || rev == "" || len(entries) != 1 || entries[0].Song.ID != "s" || entries[0].PlayedAt != 4102444800000 || !entries[0].Song.HasCover {
		t.Fatal(entries, err)
	}
	stats, err := loadStatistics(ctx, "")
	if err != nil || stats.TotalListenMS != 1900 || stats.Days["2026-12-01"].ListenMS != 1900 || len(stats.TopSongs) != 1 || stats.TopSongs[0].Title != "回声" || !stats.TopSongs[0].HasCover {
		t.Fatal(stats, err)
	}
	// 将新读取器结果与旧接口的固定样例比较，兼顾顺序、封面和累计值。
	var sample struct {
		History    struct{ Entries []recentRecord }
		Statistics struct{ Devices []deviceStatistics }
		Favorites  struct{ Selections []song }
	}
	raw, err := os.ReadFile("../core/common/src/jvmTest/resources/mygo-personal.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &sample); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(stats, mergeStatistics(stats.Revision, sample.Statistics.Devices)) || !reflect.DeepEqual(entries, recentEntries(sample.History.Entries, time.Now())) {
		t.Fatal("个人数据与旧版样例不一致")
	}
	values["favorite_songs_v1"] = `[{"liked":true,"track":{"id":"online","reference":"muslx://wy/e30?src=1","title":"线上","artist":"甲","album":"专辑","durationMs":2000,"coverUri":"封面"}}]`
	writePersonal(t, values)
	favorites, err := onlineFavorites(ctx)
	if err != nil || !reflect.DeepEqual(favorites, sample.Favorites.Selections) {
		t.Fatal(favorites, err)
	}
	wait, cancel := context.WithTimeout(ctx, 40*time.Millisecond)
	defer cancel()
	if _, _, err = loadRecent(wait, rev); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	values["sync_remote_play_stats"] = `{"z":{"songs":{"s":{"title":"先","playCount":2}}},"a":{"songs":{"s":{"title":"后","playCount":3}}}}`
	writePersonal(t, values)
	updated, err := loadStatistics(ctx, stats.Revision)
	if err != nil || updated.Revision == stats.Revision || len(updated.TopSongs) != 1 || updated.TopSongs[0].Title != "后" || updated.TopSongs[0].PlayCount != 6 {
		t.Fatal(updated, err)
	}
}
