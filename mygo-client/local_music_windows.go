package main

import (
	"context"

	"github.com/egoist/mygo"
)

func scanLocalMusic(ctx context.Context, pickFolder bool, onScanning func()) (string, error) {
	path, body := "/library/scan-local", map[string]string{}
	if pickFolder {
		dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "选择音乐文件夹", Directory: true})
		if err != nil || len(dirs) == 0 {
			return "", err
		}
		path, body = "/library/import-local", map[string]string{"path": dirs[0]}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	onScanning()
	return requestLocalScan(ctx, path, body)
}
