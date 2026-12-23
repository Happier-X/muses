package main

import (
	"encoding/json"
	"path/filepath"

	"muses/mygo-client/internal/preferences"
)

// 旧版将数字、布尔值也保存为字符串，兼容两种 JSON 表示。
func legacySession() (playbackSession, error) {
	p, err := preferences.Load(filepath.Join(appDataDirectory(), "muses_settings.preferences_pb"), "playback_snapshot", "playback_config")
	if err != nil {
		return playbackSession{}, err
	}
	var config struct {
		ShuffleEnabled json.RawMessage
		RepeatMode     string
	}
	var snapshot struct {
		Items, OriginalOrder, ShuffleOrder []struct{ SongID string }
		CurrentSongID                      string
		CurrentIndex, PositionMS           json.Number
	}
	if raw := p.String("playback_config"); raw != "" {
		if err = json.Unmarshal([]byte(raw), &config); err != nil {
			return playbackSession{}, err
		}
	}
	if raw := p.String("playback_snapshot"); raw != "" {
		if err = json.Unmarshal([]byte(raw), &snapshot); err != nil {
			return playbackSession{}, err
		}
	}
	ids := func(items []struct{ SongID string }) []string {
		result := make([]string, 0, len(items))
		for _, item := range items {
			if item.SongID != "" {
				result = append(result, item.SongID)
			}
		}
		return result
	}
	items := ids(snapshot.Items)
	original := ids(snapshot.OriginalOrder)
	if len(original) == 0 {
		original = items
	}
	shuffle := string(config.ShuffleEnabled) == "true" || string(config.ShuffleEnabled) == `"true"`
	queue := original
	if shuffle {
		queue = items
		if snapshot.ShuffleOrder != nil {
			queue = ids(snapshot.ShuffleOrder)
		}
	}
	current := snapshot.CurrentSongID
	if index, e := snapshot.CurrentIndex.Int64(); current == "" && e == nil && index >= 0 && index < int64(len(items)) {
		current = items[index]
	}
	position, _ := snapshot.PositionMS.Int64()
	return playbackSession{Original: original, Queue: queue, SongID: current, PositionMs: position, ShuffleEnabled: shuffle, RepeatMode: config.RepeatMode}, nil
}
