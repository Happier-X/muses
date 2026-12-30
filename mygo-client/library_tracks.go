package main

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// loadPlayableSongs 按 IDs 读取 Room songs 表中的未丢失曲目。
func loadPlayableSongs(ctx context.Context, ids []string) (map[string]song, error) {
	return librarySongsByID(ctx, ids, false)
}

// 刮削队列需要展示暂时离线的文件，播放队列仍只读取可用曲目。
func librarySongsByID(ctx context.Context, ids []string, includeMissing bool) (map[string]song, error) {
	result := make(map[string]song, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		const chunk = 900
		for start := 0; start < len(ids); start += chunk {
			end := min(start+chunk, len(ids))
			if err := readSongChunk(ctx, tx, ids[start:end], result, includeMissing); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func readSongChunk(ctx context.Context, tx *sql.Tx, ids []string, out map[string]song, includeMissing bool) error {
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	filter := "missing=0 AND "
	if includeMissing {
		filter = ""
	}
	rows, err := tx.QueryContext(ctx,
		"SELECT id,title,coalesce(artist,''),coalesce(albumTitle,''),durationMs,coverUri,audioQuality,path,sourceType FROM songs WHERE "+filter+"id IN ("+placeholders+")",
		args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var track song
		var cover, quality sql.NullString
		var path, source string
		if err := rows.Scan(&track.ID, &track.Title, &track.Artist, &track.Album, &track.DurationMs,
			&cover, &quality, &path, &source); err != nil {
			return err
		}
		track.HasCover = cover.Valid && strings.TrimSpace(cover.String) != ""
		if source != "ONLINE" {
			if quality.Valid {
				track.QualityLabel = quality.String
			} else {
				track.QualityLabel = audioFormat(path)
			}
		}
		out[track.ID] = track
	}
	return rows.Err()
}

// loadQueueTrack 优先读取本地曲库，在线曲目等仍由原服务解析。
func loadQueueTrack(ctx context.Context, id string) (song, error) {
	tracks, err := loadPlayableSongs(ctx, []string{id})
	if err != nil {
		return song{}, err
	}
	if track, ok := tracks[id]; ok {
		return track, nil
	}
	var track song
	if err := call(ctx, "/library/queue-track", map[string]string{"songId": id}, &track); err != nil {
		return song{}, err
	}
	if track.ID == "" {
		return song{}, errors.New("曲目已失效，请刷新列表")
	}
	return track, nil
}

// 只对查询去重，界面按播放器的原始 ID 列表展示顺序和重复项。
func loadQueueTracks(ctx context.Context, ids []string) (map[string]song, error) {
	var localIDs, onlineIDs []string
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if strings.HasPrefix(id, "online:") {
			onlineIDs = append(onlineIDs, id)
		} else {
			localIDs = append(localIDs, id)
		}
	}
	found, localErr := loadPlayableSongs(ctx, localIDs)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(onlineIDs) == 0 {
		return found, localErr
	}
	if found == nil {
		found = make(map[string]song, len(onlineIDs))
	}
	active, sessionErr := displayOnlineTracks(ctx, onlineIDs)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, t := range active {
		if _, ok := found[t.ID]; !ok && seen[t.ID] && strings.HasPrefix(t.ID, "online:") && validTrackReference(t.Path) {
			found[t.ID] = t.track()
		}
	}
	var missing []string
	for _, id := range onlineIDs {
		if _, ok := found[id]; !ok {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		for _, t := range currentCatalog.selectTracks(nil, missing) {
			if validTrackReference(t.Path) {
				found[t.ID] = t.track()
			}
		}
	}
	onlineErr := completeQueueTracks(ctx, missing, found, sessionErr)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// 两个来源相互独立，部分失败时仍交付另一侧已命中的曲目。
	return found, errors.Join(localErr, onlineErr)
}
