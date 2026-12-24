package main

import (
	"context"
	"os"

	"github.com/egoist/mygo"
)

func pickLxScript(ctx context.Context) (string, error) {
	files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:   "选择洛雪音源脚本",
		Filters: []mygo.FileFilter{{Name: "洛雪脚本", Extensions: []string{"js"}}},
	})
	if err != nil || len(files) == 0 {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	file, err := os.Open(files[0])
	if err != nil {
		return "", err
	}
	defer file.Close()
	return readLxScript(file)
}
