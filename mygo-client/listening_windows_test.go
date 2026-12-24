package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"muses/mygo-client/internal/preferences"
)

func TestListeningMigrationAndConcurrentWrites(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	ctx := t.Context()
	writePersonal(t, map[string]any{
		"recent_plays":           `{"version":"1","entries":[{"songId":"old","title":"旧曲","playedAt":"4102444800000"},{"songId":"expired","title":"过期","playedAt":"1"}]}`,
		"play_stats":             `{"version":"1","totalListenMs":"100","totalPlayCount":"7","songs":{"old":{"title":"旧曲","playCount":"3"}}}`,
		"sync_remote_play_stats": `{"phone":{"totalListenMs":110,"totalPlayCount":2}}`,
	})
	before, err := loadStatistics(ctx, "")
	if err != nil || before.TotalListenMS != 210 {
		t.Fatal(before, err)
	}
	at := time.Now()
	done := make(chan error, 10)
	for i := range 10 {
		go func() {
			done <- recordListening(ctx, &listeningEntry{SongID: fmt.Sprint(i % 2), Title: "本机"}, 100, at)
		}()
	}
	for range 10 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	stats, err := loadStatistics(ctx, before.Revision)
	if err != nil || stats.TotalPlayCount != 19 || stats.TotalListenMS != 1210 || stats.Days[at.Format("2006-01-02")].PlayCount != 10 || len(stats.TopSongs) != 3 || stats.TopSongs[0].PlayCount != 5 {
		t.Fatal(stats, err)
	}
	_, rows, err := loadRecent(ctx, "")
	if err != nil || len(rows) != 3 {
		t.Fatal(rows, err)
	}
	legacy, err := preferences.Load(filepath.Join(appDataDirectory(), "muses_settings.preferences_pb"), "play_stats")
	if err != nil || legacy.String("play_stats") != `{"version":"1","totalListenMs":"100","totalPlayCount":"7","songs":{"old":{"title":"旧曲","playCount":"3"}}}` {
		t.Fatal(legacy, err)
	}
}
func TestListeningLockCancellationAndFailure(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	ctx := t.Context()
	unlock, err := lockListening(ctx)
	if err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(ctx, 40*time.Millisecond)
	defer cancel()
	err = recordListening(short, nil, 23, time.Now())
	unlock()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if err = os.WriteFile(listeningPath(), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	p := &windowsPlayback{pendingListen: 213 * time.Millisecond}
	p.flushListenTime(ctx)
	if p.pendingListen != 213*time.Millisecond {
		t.Fatal("失败后丢失听歌时长")
	}
	if b, err := os.ReadFile(listeningPath()); err != nil || string(b) != "broken" {
		t.Fatal(string(b), err)
	}
}

func TestDesktopLocalWithoutJVM(t *testing.T) {
	db, _ := testRoomLibrary(t)
	ctx := t.Context()
	if _, err := db.Exec("UPDATE songs SET lyrics=?, lyricsFormat='lrc',artist='甲',albumTitle='乙' WHERE id='z'", "[00:01.00]Hello\n[00:01.00]你好\n[00:02.50][00:03]再见"); err != nil {
		t.Fatal(err)
	}
	// 夹具只允许健康检查，业务接口会立即使测试失败。
	q, err := desktopPlaybackQueue(ctx, map[string]any{"scope": "history", "songId": "z", "songIds": []string{"a", "0", "z", "missing"}})
	id, queue := q.ID, q.Queue
	if err != nil || id != "z" || !slices.Equal(queue, []string{"a", "z"}) {
		t.Fatal(id, queue, err)
	}
	lines, err := loadLyrics(ctx, id)
	if err != nil || len(lines) != 3 || lines[0].Translation != "你好" || lines[0].DurationMS != 1500 || lines[2].MS != 3000 {
		t.Fatal(lines, err)
	}
	if state, err := requestFavorite(ctx, id, nil); err != nil || !state.Fixed || !state.Liked {
		t.Fatal(state, err)
	}
	if cover, err := loadCover(ctx, id); err != nil || len(cover) > 0 {
		t.Fatal(cover, err)
	}
	entry, err := historyEntryFor(ctx, id)
	if err != nil || entry.Subtitle != "甲 - 乙" || entry.OnlineTrack != nil {
		t.Fatal(entry, err)
	}
	if err = recordListening(ctx, &entry, 1300, time.Now()); err != nil {
		t.Fatal(err)
	}
	if stats, err := loadStatistics(ctx, ""); err != nil || stats.TotalListenMS != 1300 || stats.TotalPlayCount != 1 {
		t.Fatal(stats, err)
	}
}

func TestLocalPlayerLifecycleWithoutEngine(t *testing.T) {
	db, _ := testRoomLibrary(t)
	ctx := t.Context()
	if _, err := db.Exec("UPDATE songs SET path=?,durationMs=4000 WHERE id='z'", testWave(t, t.TempDir())); err != nil {
		t.Fatal(err)
	}
	p := newPlayback(nil)
	defer p.finish()
	var current state
	run := func(path string, body any) {
		t.Helper()
		if err := p.request(ctx, command{path: path, body: body}, &current); err != nil || current.PlaybackError != "" {
			t.Fatal(path, err, current.PlaybackError)
		}
	}
	run("/player/play", map[string]any{"scope": "history", "songIds": []string{"z"}, "songId": "z"})
	run("/player/pause", nil)
	run("/player/seek", map[string]any{"positionMs": int64(350)})
	run("/player/resume", nil)
	run("/player/pause", nil)
	if current.SongID != "z" || current.IsPlaying {
		t.Fatal(current)
	}
	stats, err := loadStatistics(ctx, "")
	if err != nil || stats.TotalPlayCount != 1 {
		t.Fatal(stats, err)
	}
	_, entries, err := loadRecent(ctx, "")
	if err != nil || len(entries) != 1 || entries[0].Song.ID != "z" {
		t.Fatal(entries, err)
	}
}
