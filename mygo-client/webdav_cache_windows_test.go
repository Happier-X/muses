package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInvalidateOnlySelectedDAVAudio(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"song.meta", "song.mp3", "song.flac", "song2.mp3", "keep.tmp"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte{1}, 0600); err != nil {
			t.Fatal(err)
		}
	}
	c := davCache{dir: dir, meta: filepath.Join(dir, "song.meta")}
	if !c.invalidate() {
		t.Fatal(dir)
	}
	rows, err := os.ReadDir(dir)
	if err != nil || len(rows) != 2 || rows[0].Name() != "keep.tmp" || rows[1].Name() != "song2.mp3" {
		t.Fatal(rows, err)
	}
}
