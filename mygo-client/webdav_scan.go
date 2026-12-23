package main

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

var davScanLock sync.Mutex

type davScanProgress struct{ id, directory string }

var davProgress atomic.Pointer[davScanProgress]

func readScanProgress(ctx context.Context, source musicSource, out *scanProgress) error {
	if source.Type == "LOCAL" {
		return readLocalProgress(ctx, source, out)
	}
	if p := davProgress.Load(); p != nil && p.id == source.ID {
		out.File = p.directory
	}
	return nil
}

// 由宿主使用已存凭据列出一层目录。只传相对目录，不跟随响应中的外部地址。
func listSavedWebDav(ctx context.Context, source webDavSettings, directory string) ([]webDavItem, error) {
	base, err := validateWebDavURL(source.URL)
	if err != nil {
		return nil, err
	}
	dir, err := checkedWebDavPath(directory)
	if err != nil {
		return nil, err
	}
	endpoint, err := url.Parse(strings.TrimSuffix(buildWebDavURL(base.String(), dir), "/") + "/")
	if err != nil {
		return nil, err
	}
	args := map[string]string{"id": source.ID, "url": source.URL, "username": source.Username, "path": dir}
	var response struct {
		Items []struct {
			Href, LegacyURL string
			IsDirectory     bool
		}
	}
	if err := call(ctx, "/sources/webdav-list", args, &response); err != nil {
		return nil, err
	}
	if response.Items == nil {
		return nil, errors.New("WebDAV 目录响应不完整")
	}
	items := make([]webDavItem, 0, len(response.Items))
	for _, entry := range response.Items {
		item, ok := resolveDavItem(endpoint, entry.Href, entry.IsDirectory)
		if !ok {
			continue
		}
		item.LegacyURL = entry.LegacyURL
		items = append(items, item)
	}
	return items, nil
}

func discoverWebDav(ctx context.Context, source webDavSettings, list func(context.Context, webDavSettings, string) ([]webDavItem, error)) ([]webDavItem, error) {
	base, err := validateWebDavURL(source.URL)
	if err != nil {
		return nil, err
	}
	if len(source.Paths) == 0 {
		return nil, errors.New("音源没有配置目录")
	}
	visited := map[string]bool{}
	enqueue := func(dir string, queue *[]string) {
		if !visited[dir] {
			visited[dir] = true
			*queue = append(*queue, dir)
		}
	}
	seen := map[string]bool{}
	var files []webDavItem
	for _, root := range source.Paths {
		dir, err := checkedWebDavPath(root)
		if err != nil {
			return nil, err
		}
		var queue []string
		enqueue(dir, &queue)
		for len(queue) > 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			current := queue[0]
			queue = queue[1:]
			items, err := list(ctx, source, current)
			if err != nil {
				return nil, err
			}
			for _, item := range items {
				relative, ok := relativeWebDavPath(base, item.URL)
				if !ok || path.Dir(relative) != current || relative == "/" {
					continue
				}
				if item.IsDirectory {
					enqueue(relative, &queue)
					continue
				}
				if seen[relative] || !supportedAudio(item.Name) {
					continue
				}
				seen[relative] = true
				// 曲库和标签写回约定使用未转义的相对路径，实际请求时再编码一次。
				item.URL = strings.TrimRight(base.String(), "/") + relative
				files = append(files, item)
			}
		}
	}
	return files, ctx.Err()
}

func commitWebDav(ctx context.Context, source webDavSettings, files []webDavItem) (sourceScanResult, error) {
	result := sourceScanResult{Scanned: len(files)}
	err := withLibrary(ctx, true, func(tx *sql.Tx) error {
		current, err := readWebDavSettings(ctx, tx, source.ID)
		if err != nil {
			return err
		}
		if current.URL != source.URL || current.Username != source.Username || !slices.Equal(current.Paths, source.Paths) {
			return errors.New("音源配置已变化，请重新扫描")
		}
		existing, err := loadSourceRows(ctx, tx, source.ID)
		if err != nil {
			return err
		}
		oldIDs := make(map[string]bool, len(existing))
		byURL := make(map[string]string, len(existing))
		visible := 0
		for _, row := range existing {
			oldIDs[row.ID] = true
			byURL[row.Path] = row.ID
			if !row.Missing {
				visible++
			}
		}
		if shouldSkipScan(len(files), visible) {
			result.Skipped = true
			return nil
		}
		tracks := make([]songRow, 0, len(files))
		used := map[string]bool{}
		for _, item := range files {
			id := stableSongID(source.ID, item.URL)
			// 旧扫描器用解码后的地址生成编号。优先沿用旧编号，保留收藏、歌词和人工修订。
			if known := byURL[item.URL]; known != "" {
				id = known
			} else if item.LegacyURL != "" && !oldIDs[id] {
				previous := stableSongID(source.ID, item.LegacyURL)
				if oldIDs[previous] {
					id = previous
				}
			}
			if used[id] {
				return errors.New("WebDAV 歌曲路径冲突，已保留原曲库")
			}
			used[id] = true
			tracks = append(tracks, songRow{ID: id, SourceID: source.ID, SourceType: "WEBDAV", Path: item.URL, Title: strings.TrimSuffix(item.Name, path.Ext(item.Name))})
		}
		return reconcileSource(ctx, tx, source.ID, existing, tracks, &result)
	})
	if err != nil {
		return sourceScanResult{}, err
	}
	return result.normalized(source.Name), nil
}

func scanWebDavSource(ctx context.Context, id string, batch bool) (sourceScanResult, error) {
	if !davScanLock.TryLock() {
		return sourceScanResult{}, errors.New("正在扫描其他 WebDAV 音源，请稍后重试")
	}
	defer davScanLock.Unlock()
	defer davProgress.Store(nil)
	source, err := loadWebDavSettings(ctx, id)
	if err != nil {
		return sourceScanResult{}, err
	}
	files, err := discoverWebDav(ctx, source, func(ctx context.Context, s webDavSettings, dir string) ([]webDavItem, error) {
		davProgress.Store(&davScanProgress{id, dir})
		return listSavedWebDav(ctx, s, dir)
	})
	if err != nil {
		return sourceScanResult{}, err
	}
	result, err := commitWebDav(ctx, source, files)
	if err == nil && !batch {
		err = call(ctx, "/library/enqueue-untagged", map[string]any{}, &struct{}{})
	}
	return result, err
}
