package main

import (
	"bytes"
	"context"
	workflow "muses/mygo-client/internal/metadata"
)

func pickLxScript(ctx context.Context) (string, error) {
	var result struct{ Bytes []byte }
	err := call(ctx, "/sources/lx-pick", nil, &result)
	if err != nil || result.Bytes == nil {
		return "", err
	}
	return readLxScript(bytes.NewReader(result.Bytes))
}

func nativeLxStage(context.Context, map[string]string, *lxValidation) (bool, error) {
	return false, nil
}

// 安卓沿用宿主已加载的脚本实例。
func inspectInstalledLxScript(context.Context, string) (*workflow.LXCapabilities, error) {
	return nil, nil
}

func changeLxScript(ctx context.Context, path string, body map[string]any, out *lxChangeResult) error {
	return call(ctx, path, body, out)
}
