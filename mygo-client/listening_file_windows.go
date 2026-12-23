package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
	"muses/mygo-client/internal/preferences"
)

func listeningPath() string { return filepath.Join(appDataDirectory(), "listening-v1.json") }

// 锁定独立文件，替换快照时文件锁不会随旧文件失效。与同步服务的 FileChannel 共用首字节。
func lockListening(ctx context.Context) (func(), error) {
	path := listeningPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	var overlapped windows.Overlapped
	handle := windows.Handle(f.Fd())
	for {
		if err = ctx.Err(); err != nil {
			break
		}
		err = windows.LockFileEx(handle, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &overlapped)
		if err == nil {
			return func() { windows.UnlockFileEx(handle, 0, 1, 0, &overlapped); f.Close() }, nil
		}
		if !errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			break
		}
		select {
		case <-ctx.Done():
		case <-time.After(15 * time.Millisecond):
		}
	}
	f.Close()
	return nil, err
}

func readListeningLocked() (preferences.Snapshot, error) {
	raw, err := os.ReadFile(listeningPath())
	if errors.Is(err, os.ErrNotExist) {
		return preferences.Load(filepath.Join(appDataDirectory(), "muses_settings.preferences_pb"), "recent_plays", "play_stats", "sync_remote_play_stats")
	}
	if err != nil {
		return nil, err
	}
	var values map[string]string
	if json.Unmarshal(raw, &values) != nil || values == nil {
		return nil, errors.New("播放记录文件损坏，已保留原文件")
	}
	result := preferences.Snapshot{}
	for key, value := range values {
		result[key] = value
	}
	return result, nil
}

func readListening(ctx context.Context, _ string, _ ...string) (preferences.Snapshot, error) {
	unlock, err := lockListening(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	return readListeningLocked()
}

func updateListening(ctx context.Context, change func(preferences.Snapshot) error) error {
	unlock, err := lockListening(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	data, err := readListeningLocked()
	if err != nil {
		return err
	}
	if err = change(data); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return writePlayerFile(listeningPath(), data)
}

func listeningWatchPath(legacy string) string {
	path := listeningPath()
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return legacy
	}
	return path
}

// 已移除封面的曲目仍可能在历史或设备统计中保留旧图。
func listeningCover(ctx context.Context, id string) (string, error) {
	data, err := readListening(ctx, "")
	if err != nil {
		return "", err
	}
	var history struct {
		Entries []struct {
			SongID, CoverURI string
			PlayedAt         json.Number
		}
	}
	if raw := data.String("recent_plays"); raw != "" {
		if err = json.Unmarshal([]byte(raw), &history); err != nil {
			return "", err
		}
		cutoff := time.Now().Add(-183 * 24 * time.Hour).UnixMilli()
		for _, entry := range history.Entries {
			if entry.SongID == id && entry.CoverURI != "" {
				if played, e := entry.PlayedAt.Int64(); e == nil && played >= cutoff {
					return entry.CoverURI, nil
				}
			}
		}
	}
	var local storedStats
	var remote orderedValues[storedStats]
	if raw := data.String("play_stats"); raw != "" {
		if err = json.Unmarshal([]byte(raw), &local); err != nil {
			return "", err
		}
	}
	if raw := data.String("sync_remote_play_stats"); raw != "" {
		if err = json.Unmarshal([]byte(raw), &remote); err != nil {
			return "", err
		}
	}
	var result string
	visit := func(s storedStats) {
		for _, v := range s.Songs {
			if v.key == id {
				result = v.value.CoverURI
			}
		}
	}
	visit(local)
	for _, v := range remote {
		visit(v.value)
	}
	return result, nil
}
