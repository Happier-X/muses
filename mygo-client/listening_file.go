package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"muses/mygo-client/internal/preferences"
)

func listeningPath() string { return filepath.Join(appDataDirectory(), "listening-v1.json") }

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
	if err = writePlayerFile(listeningPath(), data); err != nil {
		return err
	}
	historyRevision.Add(1)
	return nil
}

func listeningWatchPath(legacy string) string {
	path := listeningPath()
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return legacy
	}
	return path
}

func writePlayerFile(path string, saved any) error {
	return writePlayerFileWithRename(path, saved, os.Rename)
}

func writePlayerFileWithRename(path string, saved any, rename func(string, string) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	return writePlayerBytes(path, data, rename)
}

func writePlayerBytes(path string, data []byte, rename func(string, string) error) error {
	return writePlayerStream(path, func(w io.Writer) error { _, err := w.Write(data); return err }, rename)
}

func writePlayerStream(path string, write func(io.Writer) error, rename func(string, string) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".player-*.tmp")
	if err != nil {
		return err
	}
	writeErr := write(tmp)
	if writeErr == nil {
		writeErr = tmp.Sync()
	}
	closeErr := tmp.Close()
	if writeErr != nil || closeErr != nil {
		os.Remove(tmp.Name())
		if writeErr != nil {
			return writeErr
		}
		return closeErr
	}
	if err := rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}
