package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"muses/mygo-client/internal/preferences"
)

// 同步下载期间播放器仍可能写入。持锁重新读取最新记录，同曲保留时间更晚的一条。
func applySyncListening(ctx context.Context, patch map[string]any) error {
	sel, ok := patch["selection"].(webdavSyncSelection)
	if !ok {
		return errors.New("缺少同步选项")
	}
	if !sel.History && !sel.Stats {
		return nil
	}
	err := updateListening(ctx, func(data preferences.Snapshot) error {
		now := time.Now()
		var current syncCapture
		if err := current.captureListening(data, sel, now); err != nil {
			return err
		}
		if sel.History {
			rows, ok := patch["history"].([]syncHistory)
			if !ok {
				return errors.New("同步历史记录缺失")
			}
			all := append(current.History, rows...)
			slices.SortStableFunc(all, func(a, b syncHistory) int { return cmp.Compare(b.PlayedAt, a.PlayedAt) })
			seen := map[string]bool{}
			cutoff := now.Add(-183 * 24 * time.Hour).UnixMilli()
			entries := make([]listeningEntry, 0, len(all))
			for _, row := range all {
				if seen[row.SongID] || row.PlayedAt < cutoff {
					continue
				}
				seen[row.SongID] = true
				item := listeningEntry{SongID: row.SongID, Title: row.Title, Subtitle: row.Subtitle, CoverURI: strValue(row.CoverURI), PlayedAt: row.PlayedAt}
				if track := row.OnlineTrack; track != nil {
					item.OnlineTrack = &historyTrack{SourceID: track.SourceID, Path: track.Path, Artist: strValue(track.Artist), Album: strValue(track.Album), DurationMS: track.DurationMs}
				}
				entries = append(entries, item)
			}
			raw, err := json.Marshal(map[string]any{"version": "1", "entries": entries})
			if err != nil {
				return err
			}
			data["recent_plays"] = string(raw)
		}
		if sel.Stats {
			if restore, ok := patch["restore"].(syncStats); ok && current.Stats.empty() {
				raw, err := json.Marshal(restore.remap(nil))
				if err != nil {
					return err
				}
				data["play_stats"] = string(raw)
			}
			remote, ok := patch["remote"].(map[string]syncStats)
			if !ok {
				return errors.New("同步统计缺失")
			}
			// 统计读取器按对象遍历歌曲明细，空明细也要写成 {}。
			if remote == nil {
				remote = map[string]syncStats{}
			}
			for id, stats := range remote {
				if stats.Songs == nil || stats.Days == nil {
					remote[id] = stats.remap(nil)
				}
			}
			raw, err := json.Marshal(remote)
			if err != nil {
				return err
			}
			data["sync_remote_play_stats"] = string(raw)
		}
		return nil
	})
	if err != nil {
		return err
	}
	sel.History, sel.Stats = false, false
	patch["selection"] = sel
	delete(patch, "history")
	delete(patch, "restore")
	delete(patch, "remote")
	return nil
}

// 桌面引擎只请求当前操作涉及的歌曲，由 Go 统一读取并清理过期记录。
func listeningCallback(ctx context.Context, cmd catalogCommand) ([]byte, error) {
	if cmd.Op == "listeningCover" {
		if len(cmd.IDs) != 1 {
			return nil, errors.New("缺少封面编号")
		}
		uri, err := listeningCover(ctx, cmd.IDs[0])
		if err != nil {
			return nil, err
		}
		return json.Marshal([]string{uri})
	}
	rows, err := onlineHistory(ctx, cmd.IDs)
	if err != nil {
		return nil, err
	}
	return json.Marshal(rows)
}

func onlineHistory(ctx context.Context, ids []string) ([]syncHistory, error) {
	wanted := make(map[string]bool, len(ids))
	for _, id := range ids {
		wanted[id] = true
	}
	data, err := readListening(ctx, "")
	if err != nil {
		return nil, err
	}
	var snapshot syncCapture
	now := time.Now()
	if err := snapshot.captureListening(data, webdavSyncSelection{History: true}, now); err != nil {
		return nil, err
	}
	if snapshot.expiredHistory {
		if err := updateListening(ctx, func(latest preferences.Snapshot) error { return changeHistory(latest, now, nil, nil) }); err != nil {
			return nil, err
		}
	}
	rows := make([]syncHistory, 0)
	for _, entry := range snapshot.History {
		if wanted[entry.SongID] && entry.OnlineTrack != nil {
			rows = append(rows, entry)
		}
	}
	return rows, nil
}
