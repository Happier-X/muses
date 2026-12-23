package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// Windows 的曲库目录与旧版 PlatformDirs 一致：%APPDATA%/muses，缺失时回退到 ~/.muses。
func libraryPath(ctx context.Context) (string, error) {
	base := strings.TrimSpace(os.Getenv("APPDATA"))
	directory := filepath.Join(base, "muses")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		directory = filepath.Join(home, ".muses")
	}
	path := filepath.Join(directory, "muses.db")
	if err := ensureLibraryDatabase(ctx, path); err != nil {
		return "", err
	}
	return path, nil
}
