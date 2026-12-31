package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestMediaScanBatchesAndRescan(t *testing.T) {
	t.Cleanup(func() { activeLocalScan.Store(nil) })
	target := mediaFolder{localSourceRow{"id", "音乐", "/Music"}, true}
	folder := fstest.MapFS{"已有.mp3": {}, "cover.jpg": {}, "链接.flac": {Mode: fs.ModeSymlink}}
	items := []mediaEntry{{File: "/Music/已有.mp3", StoreTitle: "系统标题"}}
	for i := 0; i < 53; i++ {
		folder[fmt.Sprintf("专辑/%02d.FLAC", i)] = &fstest.MapFile{}
	}
	var actions []string
	request := func(ctx context.Context, action string, files []string) ([]mediaEntry, error) {
		actions = append(actions, fmt.Sprintf("%s:%d", action, len(files)))
		switch action {
		case "list":
			return slices.Clone(items), nil
		case "index":
			for _, file := range files {
				if !strings.HasPrefix(file, "/Music/专辑/") {
					t.Fatal(file)
				}
				items = append(items, mediaEntry{File: file, StoreTitle: "系统标题"})
			}
		case "tags":
			var result []mediaEntry
			for _, file := range files {
				entry := mediaEntry{File: file}
				if file != "/Music/已有.mp3" {
					entry.Metadata = &scanMetadata{Fields: map[string]string{"title": "内嵌标题"}}
				}
				result = append(result, entry)
			}
			return result, nil
		default:
			t.Fatal(action)
		}
		return nil, nil
	}
	rows, err := collectMedia(t.Context(), target, folder, request, &scanLyrics{})
	if err != nil || len(rows) != 54 || rows[0].song(target.id).Title != "系统标题" || rows[53].Title != "内嵌标题" ||
		!slices.Equal(actions, []string{"list:0", "index:50", "index:3", "list:0", "tags:50", "tags:4"}) {
		t.Fatal(err, len(rows), actions)
	}
	progress := readScanProgress(musicSource{ID: "id", Type: "LOCAL"})
	other := readScanProgress(musicSource{ID: "other", Type: "LOCAL"})
	if progress.Current != 54 || progress.Total != 54 || other != (scanProgress{}) {
		t.Fatal(progress, other)
	}
	target.fresh = false
	actions = nil
	next, err := collectMedia(t.Context(), target, folder, request, nil)
	if err != nil || len(next) != 54 || next[53].song(target.id).ID != rows[53].song(target.id).ID || next[53].Tagged || !slices.Equal(actions, []string{"list:0"}) {
		t.Fatal(err, actions)
	}
}

func TestMediaScanRejectsInvalidBatches(t *testing.T) {
	t.Cleanup(func() { activeLocalScan.Store(nil) })
	target := mediaFolder{localSourceRow{"id", "音乐", "/Music"}, true}
	for _, mode := range []string{"short", "wrong", "cancel", "index"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			request := func(_ context.Context, action string, files []string) ([]mediaEntry, error) {
				if action == "list" {
					if mode == "index" {
						return nil, nil
					}
					return []mediaEntry{{File: "/Music/a.mp3"}}, nil
				}
				switch mode {
				case "index":
					return nil, errors.New("索引超时")
				case "short":
					return nil, nil
				case "wrong":
					return []mediaEntry{{File: "/Music/b.mp3"}}, nil
				default:
					cancel()
					return []mediaEntry{{File: files[0]}}, nil
				}
			}
			_, err := collectMedia(ctx, target, fstest.MapFS{"a.mp3": {}}, request, &scanLyrics{})
			if err == nil || mode == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatal(mode, err)
			}
		})
	}
}

func TestMediaStoreFolderBoundary(t *testing.T) {
	for _, file := range []string{"/Music2/a.mp3", "/Music/../other.mp3", "/Music//a.mp3"} {
		data := fmt.Sprintf(`{"file":%q,"path":"content://media/1"}`, file)
		if _, err := readMediaEntries(t.Context(), strings.NewReader(data), 1, "/Music", false); err == nil {
			t.Fatal(file)
		}
	}
	data := `{"file":"/Music/cover.jpg","path":"content://media/1"}
{"file":"/Music/a.mp3","path":"content://media/2"}`
	items, err := readMediaEntries(t.Context(), strings.NewReader(data), 2, "/Music", false)
	if err != nil || len(items) != 1 || items[0].File != "/Music/a.mp3" {
		t.Fatal(items, err)
	}
}
