package main

import (
	"path/filepath"
	"testing"
)

func TestWindowsInstallerPathWithSpaces(t *testing.T) {
	path := filepath.Join(t.TempDir(), "更新 目录", "Muses-v1.0.0-setup.exe")
	cmd := windowsInstallerCommand(path)
	if cmd.Dir != filepath.Dir(path) || cmd.Path != path || len(cmd.Args) != 2 || cmd.Args[0] != path || cmd.Args[1] != "/NORESTART" {
		t.Fatal(cmd)
	}
}
