package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"muses/mygo-client/internal/contract"
	downloadmeta "muses/mygo-client/internal/metadata"
	"muses/mygo-client/internal/preferences"
)

type storedDownloadTarget struct{ Kind, SourceID, Directory, Label string }

func (t storedDownloadTarget) key() string {
	if t.Kind == "" {
		t.Kind = "DEVICE"
	}
	return t.Kind + ":" + t.SourceID + ":" + t.Directory
}

type downloadSource struct{ kind, name string }

type downloadState struct {
	prefs   preferences.Snapshot
	target  storedDownloadTarget
	options []downloadOption
	labels  map[string]string
	sources map[string]downloadSource
}

func newDownloadState(prefs preferences.Snapshot) (downloadState, error) {
	d := downloadState{prefs: prefs, sources: make(map[string]downloadSource), labels: make(map[string]string)}
	d.addTarget(storedDownloadTarget{Kind: "DEVICE", Label: "设备下载目录"})
	if raw := prefs.String("download_target_v1"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &d.target); err != nil {
			return downloadState{}, err
		}
	}
	return d, nil
}

func (d *downloadState) addTarget(t storedDownloadTarget) {
	key := t.key()
	d.options = append(d.options, downloadOption{key, t.Label})
	d.labels[key] = t.Label
}

func (d *downloadState) addSource(id, name, kind, path string) {
	d.sources[id] = downloadSource{kind, name}
	switch kind {
	case "LOCAL":
		if strings.TrimSpace(path) != "" {
			d.addTarget(storedDownloadTarget{kind, id, path, name})
		}
	case "WEBDAV":
		dirs := decodeWebDavSourcePaths(path)
		if len(dirs) == 0 {
			dirs = []string{"/"}
		}
		for _, dir := range dirs {
			label := name
			if len(dirs) > 1 {
				label += " · " + dir
			}
			d.addTarget(storedDownloadTarget{kind, id, dir, label})
		}
	}
}

func (d downloadState) scrapeSource(id string) string {
	if source := d.sources[id]; source.kind == "WEBDAV" {
		return source.name
	}
	return "原 WebDAV 音源不可用"
}

// 目录变动只取消勾选。源被删除或变更类型时才需要更换保存位置。
func (d downloadState) resolve(t storedDownloadTarget) (key, label string, unavailable bool) {
	key = t.key()
	label, ok := d.labels[key]
	if !ok {
		key = ""
		label = t.Label
	}
	return key, label, t.Kind != "" && t.Kind != "DEVICE" && d.sources[t.SourceID].kind != t.Kind
}

// 只读已提交的偏好快照。写入仍由后台服务串行处理，避免覆盖下载进度。
func readDownloadState(ctx context.Context, queue bool) (downloadState, error) {
	cfg, err := platformUpdateConfig(ctx)
	if err != nil {
		return downloadState{}, err
	}
	keys := []string{"download_target_v1", "download_quality", "download_device_directory"}
	var prefs preferences.Snapshot
	if queue {
		prefs, err = downloadPreferencesSnapshot(ctx, cfg.LegacySettings, keys...)
	} else {
		prefs, err = preferences.Load(cfg.LegacySettings, keys...)
	}
	if err != nil {
		return downloadState{}, err
	}
	d, err := newDownloadState(prefs)
	if err != nil {
		return downloadState{}, err
	}
	err = withLibrary(ctx, false, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT id,name,type,coalesce(path,'') FROM sources WHERE type IN ('LOCAL','WEBDAV') ORDER BY createdAt")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, name, kind, path string
			if err := rows.Scan(&id, &name, &kind, &path); err != nil {
				return err
			}
			d.addSource(id, name, kind, path)
		}
		return rows.Err()
	})
	return d, err
}

func readDownloadPreferences(ctx context.Context, _ string) (downloadPreferences, error) {
	d, err := readDownloadState(ctx, false)
	if err != nil {
		return downloadPreferences{}, err
	}
	return d.settings(), nil
}

func (d downloadState) settings() downloadPreferences {
	key, label, unavailable := d.resolve(d.target)
	if unavailable {
		label += "（音源已删除）"
	}
	p := downloadPreferences{
		Directory: d.prefs.String("download_device_directory"), Quality: d.prefs.String("download_quality"),
		Target: key, TargetLabel: label, Targets: d.options,
	}
	if p.Quality == "" {
		p.Quality = "320k"
	}
	for _, q := range playbackQualityKeys {
		p.Qualities = append(p.Qualities, downloadOption{q, downloadQualityLabel(q)})
	}
	return p
}

// 只解码界面所需字段，忽略歌曲引用、歌词和文件校验信息。
type storedDownloadTask struct {
	ID, Status, Error, SavedLocation   string
	Quality, RequestedQuality          string
	ActualQualityLabel, QualityWarning string
	Track                              struct{ ID, Title, Artist, Album, CoverURI string }
	Target                             *storedDownloadTarget
	TotalBytes                         int64
	LocalAudioPath                     *string
	Warnings                           []string
	downloadProgress
}

func (d downloadState) tasks(ids []string, offline bool) ([]downloadTask, error) {
	raw := d.prefs.String("download_queue_v1")
	if raw == "" {
		return nil, nil
	}
	var items []storedDownloadTask
	if err := json.Unmarshal([]byte(raw), &items); err != nil || items == nil {
		return nil, errors.New("无法读取下载队列，已保留原记录")
	}
	scheduled := make(map[string]bool, len(ids))
	for _, id := range ids {
		scheduled[id] = true
	}
	tasks := make([]downloadTask, 0, len(items))
	for _, item := range items {
		track := item.Track
		task := downloadTask{
			ID: item.ID, SongID: track.ID, Title: track.Title, Artist: track.Artist, Album: track.Album,
			Status: item.Status, QualityKey: item.Quality, ActualQuality: item.ActualQualityLabel,
			QualityWarning: item.QualityWarning, Error: item.Error, Location: item.SavedLocation,
			TotalBytes: item.TotalBytes, HasLocalAudio: item.LocalAudioPath != nil,
		}
		if task.Status == "" {
			task.Status = "WAITING"
		}
		if task.QualityKey == "" {
			task.QualityKey = "320k"
		}
		if strings.HasPrefix(track.CoverURI, "https://") || strings.HasPrefix(track.CoverURI, "http://") {
			task.CoverID = "download:" + item.ID
		}
		target := d.target
		if item.Target != nil {
			target = *item.Target
			task.TargetKey = target.key()
		}
		_, task.TargetLabel, task.TargetUnavailable = d.resolve(target)
		active := contract.DownloadStatus(task.Status).Active()
		if offline && active {
			// 恢复只看任务自身已绑定的目标，默认下载目录可能已变更。
			task.Status, task.Error = downloadmeta.InterruptedDownload(task.HasLocalAudio, item.Target != nil && item.Target.Kind == "WEBDAV")
		}
		task.Active = !offline && (active || task.Status != "COMPLETED" && scheduled[item.ID])
		progress := item.downloadProgress
		if progress.DownloadedBytes == nil {
			progress.DownloadedBytes = new(int64)
		}
		progress.RequestedQualityKey = item.RequestedQuality
		progress.TargetKind = target.Kind
		progress.WarningItems = item.Warnings
		task.applyProgress(progress)
		tasks = append(tasks, task)
	}
	return tasks, nil
}
