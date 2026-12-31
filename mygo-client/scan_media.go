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
	"runtime"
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
	return importMedia(ctx, target, os.DirFS(root), request, cache)
}

const scanLyricBudget = 512 << 10

// 小批歌词直接保留，超出预算的部分按清单顺序暂存，入库时逐首回读。
type scanLyrics struct {
	dir  string
	kept int
	file *os.File
}

func (s *scanLyrics) store(item *mediaEntry) error {
	if len(item.Lyrics) <= scanLyricBudget-s.kept {
		s.kept += len(item.Lyrics)
		// 标签去掉首尾空白后可能仍引用整块原始文本。
		item.Lyrics = strings.Clone(item.Lyrics)
		return nil
	}
	if s.file == nil {
		file, err := os.CreateTemp(s.dir, "muses-scan-lyrics-*")
		if err != nil {
			return err
		}
		s.file = file
		// 安卓打开后即可移除目录项，进程被系统终止时也不会留下歌词文件。
		if runtime.GOOS == "android" {
			if err := os.Remove(file.Name()); err != nil {
				return err
			}
		}
	}
	if _, err := s.file.WriteString(item.Lyrics); err != nil {
		return err
	}
	item.lyricBytes, item.Lyrics = len(item.Lyrics), ""
	return nil
}

func (s *scanLyrics) close() {
	if s.file != nil {
		s.file.Close()
		if runtime.GOOS != "android" {
			os.Remove(s.file.Name())
		}
	}
}

// 标签读取可能耗时数分钟，全部读完再开启曲库写事务。
func importMedia(ctx context.Context, target mediaFolder, folder fs.FS, request mediaRequest, cache string) (sourceScanResult, error) {
	lyrics := scanLyrics{dir: cache}
	defer lyrics.close()
	items, err := collectMedia(ctx, target, folder, request, &lyrics)
	if err != nil {
		return sourceScanResult{}, err
	}
	if lyrics.file != nil {
		if _, err := lyrics.file.Seek(0, io.SeekStart); err != nil {
			return sourceScanResult{}, err
		}
	}
	var buf []byte
	return commitMediaRows(ctx, target, len(items), func(i int) (songRow, error) {
		item := items[i]
		items[i] = mediaEntry{}
		if item.lyricBytes > 0 {
			if buf == nil {
				buf = make([]byte, 32<<10)
			}
			var text strings.Builder
			text.Grow(item.lyricBytes)
			n, err := io.CopyBuffer(&text, io.LimitReader(lyrics.file, int64(item.lyricBytes)), buf)
			if err != nil {
				return songRow{}, err
			}
			if n != int64(item.lyricBytes) {
				return songRow{}, io.ErrUnexpectedEOF
			}
			item.Lyrics = text.String()
		}
		return item.song(target.id), nil
	})
}

// 每次只解码一行。列表和标签批次都必须与宿主报告的数量相符。
func readMediaEntries(ctx context.Context, r io.Reader, count int, root string, tags bool) ([]mediaEntry, error) {
	dec := json.NewDecoder(r)
	// 数量来自宿主，仅作为有限的容量提示，仍逐行核对实际数量。
	hint := min(max(count, 0), 16384)
	entries := make([]mediaEntry, 0, hint)
	seen := make(map[string]bool, hint)
	n := 0
	var item mediaEntry
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		item = mediaEntry{}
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

func collectMedia(ctx context.Context, target mediaFolder, folder fs.FS, request mediaRequest, lyrics *scanLyrics) ([]mediaEntry, error) {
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
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if len(tags) != len(part) {
				return nil, errors.New("音频标签读取不完整")
			}
			for j, t := range tags {
				if t.File != part[j].File {
					return nil, errors.New("音频标签与媒体文件不匹配")
				}
				item := &part[j]
				item.Metadata, item.CoverURI = t.Metadata, t.CoverURI
				item.unpackTags()
				if err := lyrics.store(item); err != nil {
					return nil, err
				}
			}
		}
		progress(i+len(part), len(items), part[len(part)-1].DisplayName)
	}
	return items, ctx.Err()
}
