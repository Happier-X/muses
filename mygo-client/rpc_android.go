package main

import (
	"context"
	"errors"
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

func loadLyricDocument(ctx context.Context, id string, doc *lyrics) error {
	return media(ctx, "/lyrics", id, doc)
}
