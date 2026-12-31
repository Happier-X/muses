package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"muses/mygo-client/internal/contract"
)

func TestServiceDownloadQueue(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	ctx := t.Context()
	raw := `[ {"id":"a","track":{"id":"song","title":"歌曲","lyrics":"原词"},"target":{},"status":"DOWNLOADING","downloadedBytes":37,"extra":true},
 {"id":"b","track":{"id":"song","title":"另一个版本"}} ]`
	writePersonal(t, map[string]any{"download_queue_v1": raw})
	s := downloadScheduler{migrateOnOpen: true}
	run := func(body string) json.RawMessage {
		t.Helper()
		out := s.reply(ctx, []byte(body))
		var reply struct{ Value json.RawMessage }
		if json.Unmarshal(out, &reply) != nil || reply.Value == nil {
			t.Fatalf("%s: %s", body, out)
		}
		return reply.Value
	}
	run(`{"cmd":"schedule","session":"s","event":"open"}`)
	if got := string(run(`{"cmd":"notification"}`)); got != `"下载中 · 歌曲"` {
		t.Fatal(got)
	}
	data := run(`{"cmd":"lookup","id":"song","byTrack":true}`)
	var view contract.DownloadLookup
	if json.Unmarshal(data, &view) != nil || view.Id != "a" || view.Quality != "320k" || view.Target.Kind != "DEVICE" || bytes.Contains(data, []byte("原词")) {
		t.Fatal(string(data))
	}
	if !bytes.Contains(run(`{"cmd":"lookup","id":"b"}`), []byte("WAITING")) {
		t.Fatal("缺少默认状态")
	}
	run(`{"cmd":"transition","request":{"cmd":"recover"}}`)
	if got := string(run(`{"cmd":"notification"}`)); got != "null" {
		t.Fatal(got)
	}
	saved, err := os.ReadFile(downloadQueuePath())
	if err != nil || !bytes.Contains(saved, []byte("PAUSED")) || !bytes.Contains(saved, []byte(`"extra":true`)) || !bytes.Contains(saved, []byte("原词")) || !bytes.Contains(saved, []byte(`"downloadedBytes":37`)) {
		t.Fatal(string(saved), err)
	}
	run(`{"cmd":"remove","id":"a"}`)
	run(`{"cmd":"remove","id":"b"}`)
	run(`{"cmd":"schedule","session":"next","event":"open"}`)
	if got := string(run(`{"cmd":"lookup","id":"song","byTrack":true}`)); got != "null" {
		t.Fatal("重启后恢复了已删除任务", got)
	}
}

func TestDownloadMigrationRejectsInvalidQueue(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	for _, raw := range []string{`[`, `[]x`, `[{}]`, `[{"id":"a","track":{"id":"1"}},{"id":"a","track":{"id":"2"}}]`} {
		writePersonal(t, map[string]any{"download_queue_v1": raw})
		if err := initializeDownloadQueue(t.Context()); !errors.Is(err, invalidDownloadQueue) {
			t.Fatalf("%s: %v", raw, err)
		}
		if _, err := os.Stat(downloadQueuePath()); !os.IsNotExist(err) {
			t.Fatal("无效数据被提交")
		}
	}
}

func BenchmarkDownloadQueueRead(b *testing.B) {
	lyric := strings.Repeat("x", 16<<10)
	items := make([]string, 256)
	for i := range items {
		items[i] = fmt.Sprintf(`{"id":"%d","track":{"id":"%d","title":"歌曲","lyrics":"%s"},"status":"DOWNLOADING"}`, i, i, lyric)
	}
	raw := []byte("[" + strings.Join(items, ",") + "]")
	b.ReportAllocs()
	for b.Loop() {
		rows, index, err := downloadRows(raw, "255", "DOWNLOADING")
		if err != nil || index != 255 || len(rows) != len(items) {
			b.Fatal(index, err)
		}
	}
}
