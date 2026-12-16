package main

import (
	"context"
	"time"

	"github.com/egoist/mygo"
)

func pickDownloadDirectory(ctx context.Context, current downloadPreferences) (downloadPreferences, error) {
	dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "选择设备下载目录", Directory: true})
	if err != nil || len(dirs) == 0 {
		return current, err
	}
	request, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	var result downloadPreferences
	err = updateDownloadPreferences(request, "directory", dirs[0], &result)
	return result, err
}

func scanLocalMusic(ctx context.Context, pickFolder bool, onScanning func()) (string, error) {
	path, body := "/library/scan-local", map[string]string{}
	if pickFolder {
		dir, err := pickLocalMusicDirectory(ctx)
		if err != nil || dir == "" {
			return "", err
		}
		path, body = "/library/import-local", map[string]string{"path": dir}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	onScanning()
	return requestLocalScan(ctx, path, body)
}

func pickLocalMusicDirectory(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "选择音乐文件夹", Directory: true})
	if err != nil || len(dirs) == 0 {
		return "", err
	}
	return dirs[0], ctx.Err()
}
