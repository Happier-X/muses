package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLxInputLimits(t *testing.T) {
	for _, raw := range []string{"", "\uFEFF  ", "\xff", strings.Repeat("a", maxLxScriptBytes+1)} {
		if _, err := readLxScript(strings.NewReader(raw)); err == nil {
			t.Fatalf("错误接收 %d 字节", len(raw))
		}
	}
	if text, err := readLxScript(strings.NewReader(strings.Repeat("a", maxLxScriptBytes))); err != nil || len(text) != maxLxScriptBytes {
		t.Fatal(err)
	}
}

func TestLxDownloads(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/from":
			http.Redirect(w, r, "/script", http.StatusTemporaryRedirect)
		case "/script":
			fmt.Fprint(w, "\uFEFF示例")
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusMovedPermanently)
		case "/invalid":
			w.Header().Set("Location", "file:///local.js")
			w.WriteHeader(302)
		case "/large":
			fmt.Fprint(w, strings.Repeat("x", maxLxScriptBytes+1))
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	if text, err := downloadLxScript(t.Context(), server.URL+"/from"); err != nil || text != "示例" {
		t.Fatal(text, err)
	}
	for _, address := range []string{"ftp://example.org/a", "https://u:p@example.org/a", server.URL + "/loop", server.URL + "/invalid", server.URL + "/large", server.URL + "/missing"} {
		if _, err := downloadLxScript(t.Context(), address); err == nil {
			t.Fatal(address)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := downloadLxScript(ctx, server.URL+"/script"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestLxCatalog(t *testing.T) {
	dir := t.TempDir()
	for file, text := range map[string]string{
		"active.js": "/**\r\n * @NAME 原名\n * @Author 甲\n * @author 乙\n * @description 内容\n * @version 1\n */ /* @name 忽略 */",
		"other.js":  "/*! @name 已禁用 */", "other.disabled": "",
		"builtin.js": "内置", "builtin.bundled": "", "extra.url": "无关",
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := loadLxFiles(t.Context(), dir, map[string]string{"active": "新名"}, func(item *lxScript, source string) error {
		if item.ID != "active" {
			t.Fatal("停用和内置脚本不应执行", item.ID)
		}
		item.Platforms = []string{"kw"}
		return nil
	})
	if err != nil || len(entries) != 2 {
		t.Fatal(entries, err)
	}
	for _, entry := range entries {
		switch entry.ID {
		case "active":
			if entry.Name != "新名" || entry.Author != "甲" || entry.Description != "内容" || entry.Version != "1" || !entry.Enabled || len(entry.Platforms) != 1 {
				t.Fatal(entry)
			}
		case "other":
			if entry.Name != "已禁用" || entry.Enabled || entry.LoadError != "" {
				t.Fatal(entry)
			}
		default:
			t.Fatal(entry)
		}
	}
	for _, id := range []string{"../x", "a/b", "a\\b", "C:x", ""} {
		if _, err := readLxEditDetails(t.Context(), id); err == nil {
			t.Fatal(id)
		}
	}
}

func TestLxQualityOptions(t *testing.T) {
	options := lxQualityOptions([]lxScript{
		{QualityKeys: []string{"master", "320k", "unknown"}},
		{QualityKeys: []string{"flac", "320k"}},
		{QualityKeys: []string{"128k"}, LoadError: "加载失败"},
	}, "192k")
	items := options.Qualities
	if options.Quality != "192k" || len(items) != 3 || items[0].Key != "320k" || items[0].HighTier || items[1].Label != "无损" || !items[1].HighTier || items[2].Key != "master" {
		t.Fatal(options)
	}
}
