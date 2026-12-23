package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

func pickDownloadDirectory(ctx context.Context, _ downloadPreferences) (downloadPreferences, error) {
	var result downloadPreferences
	err := updateDownloadPreferences(ctx, "pickDirectory", "", &result)
	return result, err
}

func scanMusicLibrary(ctx context.Context, pickFolder bool, onScanning func()) (string, error) {
	if !pickFolder {
		onScanning()
		return refreshMusicSources(ctx)
	}
	cache, err := mediaScanCache(ctx)
	if err != nil {
		return "", err
	}
	dir, err := pickLocalMusicDirectory(ctx)
	if err != nil || dir == "" {
		return "", err
	}
	onScanning()
	request, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	result, err := scanMediaFolder(request, cache, "", dir)
	return result.Message, err
}

func mediaScanCache(ctx context.Context) (string, error) {
	var result struct {
		Allowed bool
		Cache   string
	}
	if err := call(ctx, "/library/local-permission", nil, &result); err != nil {
		return "", err
	}
	if !result.Allowed {
		return "", errors.New("需要音乐和音频访问权限")
	}
	if !filepath.IsAbs(result.Cache) {
		return "", errors.New("无法访问应用缓存目录")
	}
	return result.Cache, nil
}

var mediaScanLock sync.Mutex

func scanMediaFolder(ctx context.Context, cache, id, dir string) (sourceScanResult, error) {
	var empty sourceScanResult
	if !mediaScanLock.TryLock() {
		return empty, errors.New("正在扫描其他音乐文件夹，请稍后重试")
	}
	defer mediaScanLock.Unlock()
	target, err := prepareMediaFolder(ctx, id, dir)
	if err != nil {
		return empty, err
	}
	file, err := os.CreateTemp(cache, "muses-scan-*")
	if err != nil {
		return empty, err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	args := map[string]any{"id": target.id, "path": target.path, "fresh": target.fresh, "output": filepath.Base(file.Name()), "fields": scanFieldNames, "extensions": scanExtensions}
	var reply struct{ Count *int }
	if err := call(ctx, "/sources/scan-local", args, &reply); err != nil {
		return empty, err
	}
	if reply.Count == nil {
		return empty, errors.New("未收到完整扫描结果")
	}
	rows, err := decodeMediaRows(ctx, file, target.id, *reply.Count)
	if err != nil {
		return empty, err
	}
	return commitMediaFolder(ctx, target, rows)
}

// 批量刷新只申请一次权限，拒绝后仍继续刷新远程音源。
func batchLocalScanner(ctx context.Context) func(map[string]string) (sourceScanResult, error) {
	permission := sync.OnceValues(func() (string, error) { return mediaScanCache(ctx) })
	return func(body map[string]string) (sourceScanResult, error) {
		cache, err := permission()
		if err != nil {
			return sourceScanResult{}, err
		}
		return scanMediaFolder(ctx, cache, body["id"], "")
	}
}

func scanLocalSource(ctx context.Context, body map[string]string) (sourceScanResult, error) {
	cache, err := mediaScanCache(ctx)
	if err != nil {
		return sourceScanResult{}, err
	}
	result, err := scanMediaFolder(ctx, cache, body["id"], "")
	if err == nil && body["batch"] != "true" {
		err = call(ctx, "/library/enqueue-untagged", nil, &struct{}{})
	}
	return result, err
}

func readLocalProgress(ctx context.Context, source musicSource, out *scanProgress) error {
	return call(ctx, "/sources/scan-progress", map[string]string{"id": source.ID, "type": source.Type}, out)
}

func pickLocalMusicDirectory(ctx context.Context) (string, error) {
	var result struct{ Path string }
	err := call(ctx, "/sources/pick-local-directory", nil, &result)
	return result.Path, err
}

func media(ctx context.Context, path, id string, out any) error {
	return call(ctx, path, map[string]string{"songId": id}, out)
}

func call(ctx context.Context, path string, body, out any) error {
	if body == nil {
		body = struct{}{}
	}
	return mygo.Native("muses").Call(ctx, path, body, out)
}
