package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"muses/mygo-client/internal/preferences"
)

const syncStoragePath = "/settings/sync-storage"

func readSyncSettings(ctx context.Context) (syncSettings, error) {
	cfg, err := platformUpdateConfig(ctx)
	if err != nil {
		return syncSettings{}, err
	}
	p, err := preferences.Load(cfg.LegacySettings, "webdav_sync_config", "webdav_sync_selection", "webdav_sync_device_id", "webdav_sync_last_success")
	if err != nil {
		return syncSettings{}, err
	}
	return decodeSyncSettings(p)
}

func decodeSyncSettings(p preferences.Snapshot) (syncSettings, error) {
	s := syncSettings{Config: syncConfig{Directory: "MusesSync"}, DeviceID: p.String("webdav_sync_device_id"), LastSync: p.Long("webdav_sync_last_success", 0)}
	if raw := p.String("webdav_sync_config"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &s.Config); err != nil {
			return syncSettings{}, errors.New("本机同步配置格式无效")
		}
	}
	if raw := p.String("webdav_sync_selection"); raw != "" {
		s.Selection = json.RawMessage(raw)
	}
	return s, nil
}

func writeSyncSettings(ctx context.Context, body map[string]any) (syncSettings, error) {
	if err := call(ctx, syncStoragePath, body, &struct{}{}); err != nil {
		return syncSettings{}, err
	}
	return readSyncSettings(ctx)
}

type syncLocalStore struct{}

func (syncLocalStore) apply(ctx context.Context, patch map[string]any) error {
	if err := applySyncListening(ctx, patch); err != nil {
		return err
	}
	return call(ctx, syncStoragePath, patch, &struct{}{})
}

func (syncLocalStore) capture(ctx context.Context, key string, sel webdavSyncSelection) (syncCapture, error) {
	cfg, err := platformUpdateConfig(ctx)
	if err != nil {
		return syncCapture{}, err
	}
	baseline := "webdav_sync_baseline_" + key
	keys := []string{baseline}
	if sel.Preferences {
		keys = append(keys, syncPreferenceKeys...)
	}
	prefs, err := preferences.Load(cfg.LegacySettings, keys...)
	if err != nil {
		return syncCapture{}, err
	}
	var data syncCapture
	if raw := prefs.String(baseline); raw != "" {
		if err = json.Unmarshal([]byte(raw), &data.Baseline); err != nil {
			return syncCapture{}, errors.New("本机同步基线格式无效")
		}
	}
	if sel.Preferences {
		data.Preferences = map[string]any{}
		for _, k := range syncPreferenceKeys {
			if v, ok := prefs[k]; ok && validSyncPreference(k, v) {
				data.Preferences[k] = v
			}
		}
	}
	if sel.Sources {
		data.Scripts, err = readSyncScripts(ctx, filepath.Join(filepath.Dir(cfg.LegacySettings), "lxscripts"))
		if err != nil {
			return syncCapture{}, err
		}
	}
	if sel.History || sel.Stats {
		var wanted []string
		if sel.History {
			wanted = append(wanted, "recent_plays")
		}
		if sel.Stats {
			wanted = append(wanted, "play_stats")
		}
		listening, err := readListening(ctx, cfg.LegacySettings, wanted...)
		if err != nil {
			return syncCapture{}, err
		}
		if err = data.captureListening(listening, sel, time.Now()); err != nil {
			return syncCapture{}, err
		}
	}
	return data, nil
}

// 统计只取本机贡献，远端设备的统计由合并步骤按设备编号处理。
func (data *syncCapture) captureListening(p preferences.Snapshot, sel webdavSyncSelection, now time.Time) error {
	if raw := p.String("recent_plays"); sel.History && raw != "" {
		var history struct{ Entries []json.RawMessage }
		if err := json.Unmarshal([]byte(raw), &history); err != nil {
			return errors.New("本机历史记录格式无效")
		}
		cutoff := now.Add(-183 * 24 * time.Hour).UnixMilli()
		for _, entry := range history.Entries {
			var row struct {
				SongID      string
				Title       *string
				Subtitle    string
				CoverURI    *string
				PlayedAt    json.Number
				OnlineTrack *syncOnline
			}
			if json.Unmarshal(entry, &row) != nil || row.SongID == "" || row.Title == nil {
				continue
			}
			played, err := row.PlayedAt.Int64()
			if err != nil {
				continue
			}
			if played < cutoff {
				data.expiredHistory = true
				continue
			}
			data.History = append(data.History, syncHistory{SongID: row.SongID, Title: *row.Title, Subtitle: row.Subtitle, CoverURI: row.CoverURI, PlayedAt: played, OnlineTrack: row.OnlineTrack})
		}
	}
	if raw := p.String("play_stats"); sel.Stats && raw != "" {
		var stats storedStats
		if err := json.Unmarshal([]byte(raw), &stats); err != nil {
			return errors.New("本机播放统计格式无效")
		}
		data.Stats = syncStats{TotalListenMs: int64(stats.TotalListenMS), TotalPlayCount: int64(stats.TotalPlayCount.count()), Days: map[string]syncDay{}, Songs: map[string]syncSongCount{}}
		for date, day := range stats.Days {
			data.Stats.Days[date] = syncDay{ListenMs: int64(day.ListenMS), PlayCount: int64(day.PlayCount.count())}
		}
		for _, entry := range stats.Songs {
			song := entry.value
			if song.Title == nil {
				continue
			}
			item := syncSongCount{SongID: entry.key, Title: *song.Title, Subtitle: song.Subtitle, PlayCount: int64(song.PlayCount.count())}
			if song.CoverURI != "" {
				item.CoverURI = &song.CoverURI
			}
			data.Stats.Songs[entry.key] = item
		}
	}
	return nil
}

// 读取失败要终止本次同步，避免把暂时不可读的脚本当作缺失。
func readSyncScripts(ctx context.Context, dir string) (map[string]syncScript, error) {
	scripts := map[string]syncScript{}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return scripts, nil
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		id, ok := strings.CutSuffix(entry.Name(), ".js")
		if !ok || !entry.Type().IsRegular() {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dir, id+".bundled")); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if !syncScriptID.MatchString(id) {
			return nil, errors.New("自定义音源编号不符合同步要求")
		}
		source, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		_, err = os.Lstat(filepath.Join(dir, id+".disabled"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		script := syncScript{ID: id, Source: string(source), Enabled: errors.Is(err, os.ErrNotExist)}
		path := filepath.Join(dir, id+".url")
		info, err := os.Lstat(path)
		if err == nil {
			if !info.Mode().IsRegular() {
				return nil, errors.New("音源网址文件类型异常")
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			url := string(raw)
			script.SourceURL = &url
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		scripts[id] = script
	}
	return scripts, nil
}

func (s syncStats) empty() bool {
	return s.TotalListenMs == 0 && s.TotalPlayCount == 0 && len(s.Days) == 0 && len(s.Songs) == 0
}
