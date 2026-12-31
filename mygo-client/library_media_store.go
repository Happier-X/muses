package main

import (
	"context"
	"database/sql"
	"errors"
	"path"
	"strings"
	"time"
)

// 安卓媒体库以内容 URI 播放，Go 按文件路径生成稳定歌曲 ID。
type mediaFolder struct {
	localSourceRow
	fresh bool
}

func mediaDirectory(raw string) (string, error) {
	dir := strings.TrimRight(raw, "/")
	if !path.IsAbs(dir) || dir == "/" || path.Clean(dir) != dir || strings.ContainsRune(dir, 0) {
		return "", errors.New("音乐目录无效")
	}
	return dir, nil
}

func independentMediaFolder(rows []localSourceRow, id, dir string) error {
	for _, row := range rows {
		other := strings.TrimRight(row.path, "/")
		if row.id == id || other == "" {
			continue
		}
		if dir == other || strings.HasPrefix(dir, other+"/") || strings.HasPrefix(other, dir+"/") {
			return errors.New("该目录与已添加的音乐文件夹重叠，请重新选择")
		}
	}
	return nil
}

func prepareMediaFolder(ctx context.Context, id, selected string) (mediaFolder, error) {
	var target mediaFolder
	err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		rows, err := localSourceRows(ctx, tx)
		if err != nil {
			return err
		}
		if id != "" {
			for _, row := range rows {
				if row.id == id {
					target.localSourceRow = row
					return nil
				}
			}
			return errors.New("找不到本地音源，请刷新列表")
		}
		dir, err := mediaDirectory(selected)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if strings.TrimRight(row.path, "/") == dir {
				target.localSourceRow = row
				return nil
			}
		}
		if err := independentMediaFolder(rows, "", dir); err != nil {
			return err
		}
		key, err := randomLocalSourceID()
		if err != nil {
			return err
		}
		target = mediaFolder{localSourceRow{key, path.Base(dir), dir}, true}
		return nil
	})
	return target, err
}

func editMediaFolder(ctx context.Context, id, name, dir string) (string, error) {
	message := "已更新音源名称"
	err := withLibrary(ctx, true, func(tx *sql.Tx) error {
		if err := renameLocal(ctx, tx, id, name); err != nil {
			return err
		}
		rows, err := localSourceRows(ctx, tx)
		if err != nil {
			return err
		}
		if err := independentMediaFolder(rows, id, dir); err != nil {
			return err
		}
		for _, row := range rows {
			if row.id == id && row.path != dir {
				message = "已更新音源目录，请扫描以刷新曲库"
				_, err = tx.ExecContext(ctx, "UPDATE sources SET path=? WHERE id=? AND type='LOCAL'", dir, id)
				return err
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return message, nil
}

type mediaEntry struct {
	Metadata                                                                      *scanMetadata
	File, Path, DisplayName, Title, Artist, Album, CoverURI, Lyrics, AudioQuality string
	StoreTitle, StoreArtist, StoreAlbum                                           string
	DurationMs                                                                    int64
	Tagged                                                                        bool
	lyricBytes                                                                    int
}

func (track *mediaEntry) unpackTags() {
	if track.Metadata != nil {
		track.Tagged = true
		track.Title, track.Artist, track.Album, track.Lyrics = track.Metadata.tags(false)
		track.AudioQuality = track.Metadata.quality()
		track.Metadata = nil
		track.StoreTitle, track.StoreArtist, track.StoreAlbum = "", "", ""
	}
}

func (track mediaEntry) song(sourceID string) songRow {
	id := stableSongID(sourceID, track.File)
	row := songRow{ID: id, SourceID: sourceID, SourceType: "LOCAL", Path: track.Path,
		DurationMs: track.DurationMs, DurationSec: track.DurationMs / 1000}
	track.unpackTags()
	if track.Tagged {
		row.TagsVersion = songTagsVersion
		row.CoverURI = optionalText(track.CoverURI)
		row.AudioQuality = optionalText(track.AudioQuality)
		if row.Lyrics = optionalText(track.Lyrics); row.Lyrics.Valid {
			row.LyricsSource = optionalText("embedded")
		}
	} else {
		track.Title, track.Artist, track.Album = track.StoreTitle, track.StoreArtist, track.StoreAlbum
	}
	row.Title = track.Title
	if strings.TrimSpace(row.Title) == "" {
		row.Title = strings.TrimSuffix(track.DisplayName, path.Ext(track.DisplayName))
	}
	row.Artist, row.AlbumTitle = optionalText(track.Artist), optionalText(track.Album)
	return row
}

func commitMediaRows(ctx context.Context, target mediaFolder, count int, read func(int) (songRow, error)) (sourceScanResult, error) {
	result := sourceScanResult{Scanned: count}
	err := withLibrary(ctx, true, func(tx *sql.Tx) error {
		// 扫描期间可能编辑或移除音源，必须在写事务里重新核对。
		rows, err := localSourceRows(ctx, tx)
		if err != nil {
			return err
		}
		if target.fresh {
			if err := independentMediaFolder(rows, "", target.path); err != nil {
				return err
			}
			now := time.Now().UnixMilli()
			if _, err := tx.ExecContext(ctx, "INSERT INTO sources(id,name,type,path,createdAt,updatedAt) VALUES(?,?,'LOCAL',?,?,?)", target.id, target.name, target.path, now, now); err != nil {
				return err
			}
		} else {
			found := false
			for _, row := range rows {
				if row.id == target.id && row.path == target.path {
					found = true
					break
				}
			}
			if !found {
				return errors.New("音源已变化，请重新扫描")
			}
		}
		existing, err := loadSourceRows(ctx, tx, target.id)
		if err != nil {
			return err
		}
		visible := 0
		for _, row := range existing {
			if !row.Missing {
				visible++
			}
		}
		if shouldSkipScan(count, visible) {
			result.Skipped = true
			return nil
		}
		return reconcileRows(ctx, tx, target.id, existing, count, read, &result)
	})
	if err != nil {
		return sourceScanResult{}, err
	}
	return result.normalized(target.name), nil
}
