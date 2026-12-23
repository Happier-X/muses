package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
)

type localProgress struct {
	id    string
	value scanProgress
}

var activeLocalScan atomic.Pointer[localProgress]
var localScanLock sync.Mutex

func readLocalProgress(ctx context.Context, source musicSource, out *scanProgress) error {
	if current := activeLocalScan.Load(); current != nil && current.id == source.ID {
		*out = current.value
	}
	return nil
}

const mediaBatchSize = 50

// 媒体库只负责列出系统记录、补建索引和解码文件，Go 统一控制扫描顺序和进度。
type mediaRequest func(context.Context, string, []string) ([]mediaEntry, error)

func scanMediaFolder(ctx context.Context, cache, id, dir string) (sourceScanResult, error) {
	var empty sourceScanResult
	if !localScanLock.TryLock() {
		return empty, errors.New("正在扫描其他音乐文件夹，请稍后重试")
	}
	defer localScanLock.Unlock()
	defer activeLocalScan.Store(nil)
	target, err := prepareMediaFolder(ctx, id, dir)
	if err != nil {
		return empty, err
	}
	root, err := mediaDirectory(target.path)
	if err != nil {
		return empty, err
	}
	request := func(ctx context.Context, action string, files []string) ([]mediaEntry, error) {
		args := map[string]any{"action": action, "path": root, "id": target.id, "fresh": target.fresh}
		if files != nil {
			args["files"] = files
		}
		if action == "tags" {
			args["fields"] = scanFieldNames
		}
		var reply struct{ Count *int }
		if action == "index" {
			if err := call(ctx, "/sources/scan-local", args, &reply); err != nil {
				return nil, err
			}
			if reply.Count == nil || *reply.Count != len(files) {
				return nil, errors.New("媒体索引未完成，请重新扫描")
			}
			return nil, nil
		}
		file, err := os.CreateTemp(cache, "muses-scan-*")
		if err != nil {
			return nil, err
		}
		defer os.Remove(file.Name())
		defer file.Close()
		args["output"] = filepath.Base(file.Name())
		if err := call(ctx, "/sources/scan-local", args, &reply); err != nil {
			return nil, err
		}
		if reply.Count == nil {
			return nil, errors.New("未收到完整扫描结果")
		}
		return readMediaEntries(ctx, file, *reply.Count, root, action == "tags")
	}
	rows, err := collectMedia(ctx, target, os.DirFS(root), request)
	if err != nil {
		return empty, err
	}
	return commitMediaFolder(ctx, target, rows)
}

// 每次只解码一行。列表和标签批次都必须与宿主报告的数量相符。
func readMediaEntries(ctx context.Context, r io.Reader, count int, root string, tags bool) ([]mediaEntry, error) {
	dec := json.NewDecoder(r)
	var entries []mediaEntry
	seen := map[string]bool{}
	n := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var item mediaEntry
		err := dec.Decode(&item)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		n++
		if n > count || strings.ContainsRune(item.File, 0) || !strings.HasPrefix(item.File, root+"/") || path.Clean(item.File) != item.File || seen[item.File] ||
			(!tags && !strings.HasPrefix(item.Path, "content://media/")) {
			return nil, errors.New("系统媒体库返回了无效或重复的歌曲")
		}
		if !supportedAudio(item.File) {
			continue
		}
		seen[item.File] = true
		entries = append(entries, item)
	}
	if n != count {
		return nil, errors.New("扫描结果不完整，请重新扫描")
	}
	return entries, nil
}

func collectMedia(ctx context.Context, target mediaFolder, folder fs.FS, request mediaRequest) ([]songRow, error) {
	root := strings.TrimRight(target.path, "/")
	progress := func(current, total int, file string) {
		activeLocalScan.Store(&localProgress{target.id, scanProgress{Current: current, Total: total, File: file}})
	}
	items, err := request(ctx, "list", nil)
	if err != nil {
		return nil, err
	}
	known := make(map[string]bool, len(items))
	for _, item := range items {
		known[item.File] = true
	}
	var missing []string
	err = fs.WalkDir(folder, ".", func(name string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// 分区存储下可能只有媒体库访问权，仍以系统记录为准。
		if errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if entry.Type().IsRegular() && supportedAudio(name) {
			file := root + "/" + name
			if !known[file] {
				missing = append(missing, file)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for i := 0; i < len(missing); i += mediaBatchSize {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		part := missing[i:min(i+mediaBatchSize, len(missing))]
		progress(i, 0, path.Base(part[0]))
		if _, err := request(ctx, "index", part); err != nil {
			return nil, err
		}
	}
	if len(missing) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		items, err = request(ctx, "list", nil)
		if err != nil {
			return nil, err
		}
	}
	rows := make([]songRow, 0, len(items))
	for i := 0; i < len(items); i += mediaBatchSize {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		part := items[i:min(i+mediaBatchSize, len(items))]
		progress(i, len(items), part[0].DisplayName)
		if target.fresh {
			files := make([]string, len(part))
			for j, item := range part {
				files[j] = item.File
			}
			tags, err := request(ctx, "tags", files)
			if err != nil {
				return nil, err
			}
			if len(tags) != len(part) {
				return nil, errors.New("音频标签读取不完整")
			}
			for j, t := range tags {
				if t.File != part[j].File {
					return nil, errors.New("音频标签与媒体文件不匹配")
				}
				part[j].Metadata = t.Metadata
				part[j].CoverURI = t.CoverURI
			}
		}
		for _, item := range part {
			rows = append(rows, item.song(target.id))
		}
		progress(len(rows), len(items), part[len(part)-1].DisplayName)
	}
	return rows, ctx.Err()
}
