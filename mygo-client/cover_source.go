package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"muses/mygo-client/internal/preferences"
)

// 曲库封面优先。下载任务单独按任务编号查找，不能将保存位置当作封面路径。
func resolveCover(ctx context.Context, id string) (primary, fallback string) {
	if id == "" {
		return "", ""
	}
	if key, ok := strings.CutPrefix(id, "download:"); ok {
		return preferenceCover(ctx, "download_queue_v1", key), ""
	}
	_ = withLibrary(ctx, false, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, "SELECT coalesce(coverUri,'') FROM songs WHERE id=?", id).Scan(&primary)
	})
	if strings.TrimSpace(primary) != "" {
		return primary, ""
	}
	if strings.HasPrefix(id, "online:") {
		if active, err := displayOnlineTracks(ctx, []string{id}); err == nil {
			for _, t := range active {
				if t.ID == id && t.CoverURI != "" {
					return "", t.CoverURI
				}
			}
		}
		for _, t := range currentCatalog.selectTracks(nil, []string{id}) {
			if t.CoverURI != "" {
				return "", t.CoverURI
			}
		}
		if uri := preferenceCover(ctx, "favorite_songs_v1", id); uri != "" {
			return "", uri
		}
	}
	fallback, _ = listeningCover(ctx, id)
	return "", fallback
}

func preferenceCover(ctx context.Context, key, id string) string {
	cfg, err := platformUpdateConfig(ctx)
	if err != nil {
		return ""
	}
	var prefs preferences.Snapshot
	if key == "download_queue_v1" {
		prefs, err = downloadPreferencesSnapshot(ctx, cfg.LegacySettings)
	} else {
		prefs, err = preferences.Load(cfg.LegacySettings, key)
	}
	if err != nil {
		return ""
	}
	var entries []struct {
		ID    string
		Track struct{ ID, Reference, CoverURI string }
	}
	if json.Unmarshal([]byte(prefs.String(key)), &entries) != nil {
		return ""
	}
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if key == "download_queue_v1" {
			if e.ID == id && (strings.HasPrefix(e.Track.CoverURI, "https://") || strings.HasPrefix(e.Track.CoverURI, "http://")) {
				return e.Track.CoverURI
			}
		} else if e.Track.ID == id && validTrackReference(e.Track.Reference) {
			return e.Track.CoverURI
		}
	}
	return ""
}

// 已移除封面的曲目仍可能在历史或设备统计中保留旧图。
func listeningCover(ctx context.Context, id string) (string, error) {
	data, _, err := listenSnapshot(ctx, "", "recent_plays", "play_stats", "sync_remote_play_stats")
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
