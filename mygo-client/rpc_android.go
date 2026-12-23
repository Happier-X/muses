package main

import (
	"context"
	"errors"

	"github.com/egoist/mygo"
)

func pickDownloadDirectory(ctx context.Context, _ downloadPreferences) (downloadPreferences, error) {
	var result downloadPreferences
	err := updateDownloadPreferences(ctx, "pickDirectory", "", &result)
	return result, err
}

func scanMusicLibrary(ctx context.Context, pickFolder bool, onScanning func()) (string, error) {
	if err := allowLocalScan(ctx); err != nil {
		return "", err
	}
	if !pickFolder {
		onScanning()
		return refreshMusicSources(ctx)
	}
	result, err := requestLocalScanResult(ctx, "/library/import-local", map[string]string{"name": "本地音源"})
	return result.Message, err
}

func allowLocalScan(ctx context.Context) error {
	var result struct{ Allowed bool }
	if err := call(ctx, "/library/local-permission", nil, &result); err != nil {
		return err
	}
	if !result.Allowed {
		return errors.New("需要音乐和音频访问权限")
	}
	return nil
}

func scanLocalSource(ctx context.Context, body map[string]string) (sourceScanResult, error) {
	if err := allowLocalScan(ctx); err != nil {
		return sourceScanResult{}, err
	}
	var result sourceScanResult
	err := call(ctx, "/sources/scan-local", body, &result)
	return result, err
}

func readScanProgress(ctx context.Context, source musicSource, out *scanProgress) error {
	return remoteScanProgress(ctx, source, out)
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
