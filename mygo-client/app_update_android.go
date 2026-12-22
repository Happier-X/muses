package main

import (
	"context"
	"errors"
	"path/filepath"

	"muses/mygo-client/internal/updater"
)

func platformUpdateConfig(ctx context.Context) (updater.Config, error) {
	var info struct{ Version, Package, FilesDir string }
	if err := call(ctx, "/platform/update-info", nil, &info); err != nil {
		return updater.Config{}, err
	}
	if info.FilesDir == "" || info.Package == "" {
		return updater.Config{}, errors.New("安卓宿主未返回应用目录")
	}
	channel := ""
	if info.Package == "com.miui.player" {
		channel = "-mi"
	}
	return updater.Config{Version: info.Version, Directory: filepath.Join(info.FilesDir, "updates"),
		LegacySettings: filepath.Join(info.FilesDir, "muses_settings.preferences_pb"), AllowAutomatic: true,
		AssetName: func(tag string) string { return "muses-" + tag + channel + ".apk" }}, nil
}

func platformInstallUpdate(ctx context.Context, path, _ string) (string, error) {
	var receipt struct{ Message string }
	err := call(ctx, "/platform/install-update", map[string]string{"name": filepath.Base(path)}, &receipt)
	return receipt.Message, err
}

// 系统安装器由用户在应用前台确认。
func installUpdateOnExit() {}
