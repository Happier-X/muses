package main

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"
)

type syncSourceRow struct {
	ID, Name, URL  string
	Path, Username sql.NullString
	Updated        int64
}

func syncText(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	return &value.String
}
func (r syncSourceRow) export() syncSource {
	v := syncSource{Name: r.Name, URL: r.URL, Path: syncText(r.Path), Username: syncText(r.Username)}
	v.ID = v.key()
	return v
}
func readSyncSources(ctx context.Context, tx *sql.Tx) (map[string]syncSourceRow, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id,name,coalesce(url,''),path,username,updatedAt FROM sources WHERE type='WEBDAV' ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]syncSourceRow{}
	for rows.Next() {
		var row syncSourceRow
		if err := rows.Scan(&row.ID, &row.Name, &row.URL, &row.Path, &row.Username, &row.Updated); err != nil {
			return nil, err
		}
		result[row.ID] = row
	}
	return result, rows.Err()
}
func syncReferences(history []syncHistory, stats syncStats) map[string]bool {
	ids := map[string]bool{}
	for _, entry := range history {
		ids[entry.SongID] = true
	}
	for id := range stats.Songs {
		ids[id] = true
	}
	return ids
}

func exportSyncLibrary(ctx context.Context, s *syncSnapshot, baseline syncSnapshot, sel webdavSyncSelection) (map[string]syncSourceRow, error) {
	var captured map[string]syncSourceRow
	err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		var err error
		captured, err = readSyncSources(ctx, tx)
		if err != nil {
			return err
		}
		if sel.Sources {
			values := map[string]syncSource{}
			for _, id := range slices.Sorted(maps.Keys(captured)) {
				src := captured[id].export()
				if syncURL(src.URL) {
					values[src.ID] = src
				}
			}
			s.Sources = stampFields(values, baseline.Sources, s.UpdatedAt, s.DeviceID)
		}
		ids := map[string]string{}
		for _, id := range slices.Sorted(maps.Keys(syncReferences(s.History, s.Stats))) {
			row, found, err := loadSongRow(ctx, tx, id)
			if err != nil {
				return err
			}
			if !found {
				continue
			}
			t := syncTrack{ID: id, SourceID: row.SourceID, Path: row.Path, Title: row.Title, Artist: syncText(row.Artist), Album: syncText(row.AlbumTitle), DurationMs: row.DurationMs, CoverURI: syncCover(syncText(row.CoverURI))}
			switch row.SourceType {
			case "ONLINE":
				if !strings.HasPrefix(row.Path, "muslx://") || !strings.HasPrefix(id, "online:") {
					continue
				}
				t.Online = true
			case "WEBDAV":
				source, ok := captured[row.SourceID]
				if !ok || !syncURL(source.URL) || !syncURL(row.Path) || !strings.HasPrefix(row.Path, strings.TrimRight(source.URL, "/")+"/") {
					continue
				}
				t.SourceID = source.export().ID
				t.ID = stableSongID(t.SourceID, row.Path)
			default:
				continue
			}
			ids[id] = t.ID
			s.Tracks = append(s.Tracks, t)
		}
		for i, h := range s.History {
			s.History[i].SongID = mappedSyncID(ids, h.SongID)
			s.History[i].CoverURI = syncCover(h.CoverURI)
		}
		s.Stats = s.Stats.remap(ids)
		return nil
	})
	return captured, err
}

// 上传期间用户对音源的编辑优先，已有曲目的标签和歌词不覆盖。
func importSyncLibrary(ctx context.Context, captured map[string]syncSourceRow, out syncSnapshot, remote []syncSnapshot, sel webdavSyncSelection) (map[string]string, error) {
	mappings := map[string]string{}
	err := withLibrary(ctx, true, func(tx *sql.Tx) error {
		current, err := readSyncSources(ctx, tx)
		if err != nil {
			return err
		}
		local := map[string]string{}
		for _, id := range slices.Sorted(maps.Keys(captured)) {
			local[captured[id].export().ID] = id
		}
		for key, entry := range out.Sources {
			id, exists := local[key]
			if exists && current[id] != captured[id] {
				delete(local, key)
				continue
			}
			if !sel.Sources {
				continue
			}
			v := entry.Value
			if exists {
				_, err = tx.ExecContext(ctx, "UPDATE sources SET name=?,url=?,path=?,username=?,updatedAt=? WHERE id=? AND type='WEBDAV'", v.Name, v.URL, v.Path, v.Username, entry.ChangedAt, id)
			} else {
				id = key
				var res sql.Result
				res, err = tx.ExecContext(ctx, "INSERT INTO sources(id,name,type,url,path,username,createdAt,updatedAt) VALUES(?,?,'WEBDAV',?,?,?,?,?) ON CONFLICT(id) DO NOTHING", id, v.Name, v.URL, v.Path, v.Username, entry.ChangedAt, entry.ChangedAt)
				if err == nil {
					n, e := res.RowsAffected()
					if e != nil {
						return e
					}
					if n == 0 {
						continue
					}
					local[key] = id
				}
			}
			if err != nil {
				return err
			}
		}
		refs := map[string]bool{}
		all := append(slices.Clone(remote), out)
		for _, s := range all {
			if sel.History {
				for _, h := range s.History {
					refs[h.SongID] = true
				}
			}
			if sel.Stats {
				for k := range s.Stats.Songs {
					refs[k] = true
				}
			}
		}
		changed := false
		for _, s := range all {
			for _, t := range s.Tracks {
				if !refs[t.ID] {
					continue
				}
				delete(refs, t.ID)
				id, source, kind := t.ID, t.SourceID, "ONLINE"
				if !t.Online {
					source = local[t.SourceID]
					if source == "" || current[source] != captured[source] {
						continue
					}
					id, kind = stableSongID(source, t.Path), "WEBDAV"
				}
				mappings[t.ID] = id
				prev, found, err := loadSongRow(ctx, tx, id)
				if err != nil {
					return err
				}
				if found {
					if prev.SourceType != kind {
						return errors.New("同步曲目标识冲突")
					}
					continue
				}
				row := songRow{ID: id, SourceID: source, SourceType: kind, Path: t.Path, Title: t.Title, Artist: optionalText(strValue(t.Artist)), AlbumTitle: optionalText(strValue(t.Album)), DurationMs: t.DurationMs, DurationSec: t.DurationMs / 1000, CoverURI: optionalText(strValue(syncCover(t.CoverURI)))}
				if err := upsertSong(ctx, tx, row); err != nil {
					return err
				}
				changed = true
			}
		}
		if changed {
			return rebuildDerivedIndexes(ctx, tx)
		}
		return nil
	})
	return mappings, err
}
