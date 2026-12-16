package main

import (
	"context"
	"errors"
	"io"
	"os"
	"unicode/utf8"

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
	data, err := io.ReadAll(io.LimitReader(file, maxLxScriptBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxLxScriptBytes {
		return "", errors.New("脚本超过 2 MiB")
	}
	if !utf8.Valid(data) {
		return "", errors.New("请选择 UTF-8 编码的脚本")
	}
	return string(data), nil
}
