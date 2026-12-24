package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsLogSession(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LOCALAPPDATA", dir)
	t.Setenv("APPDATA", dir)
	path := crashFile(appDataDirectory())
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	old := "[2026-01-02 03:04:05.006][ERROR][旧] 不导出\n"
	current := "[2026-01-02 03:04:05.007][WARN][新] 警告\r\n堆栈\r\n[2026-01-02 03:04:05.008][ERROR][新] 异常\n"
	if err := os.WriteFile(path, []byte(old+current), 0600); err != nil {
		t.Fatal(err)
	}
	for _, offset := range []int{-1, len(old), len(old+current) + 1} {
		handshake := fmt.Sprintf("{\"port\":23456,\"token\":\"test\",\"version\":\"2\",\"logOffset\":%d}", offset)
		if err := os.WriteFile(filepath.Join(dir, "Muses", "engine.json"), []byte(handshake), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := readErrorLog(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if offset != len(old) {
			if got != "" {
				t.Fatal(got)
			}
			continue
		}
		if strings.Contains(got, "不导出") || !strings.Contains(got, "v2 @") || !strings.HasSuffix(got, "--- WARN  2026-01-02 03:04:05 [新] 警告\n    堆栈\n--- ERROR 2026-01-02 03:04:05 [新] 异常") {
			t.Fatal(got)
		}
	}
}
