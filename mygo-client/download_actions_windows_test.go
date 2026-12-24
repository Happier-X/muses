package main

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestDownloadBatchSelection(t *testing.T) {
	q := downloadQueue{Tasks: []downloadTask{
		{ID: "a", Status: "WAITING"}, {ID: "b", Status: "COMPLETED"}, {ID: "c", Status: "PENDING_UPLOAD"}, {ID: "d", Status: "PENDING_UPLOAD", Active: true}, {ID: "e", Status: "PAUSED"}},
		ScrapeUploading: "1", ScrapeUploads: []pendingScrapeUpload{{ID: "1"}, {ID: "2"}, {ID: "3"}}}
	q.markScrapeUploads([]string{"2"})
	if !q.ScrapeScheduled || !q.ScrapeUploads[0].Uploading || !q.ScrapeUploads[1].Queued {
		t.Fatal(q)
	}
	tasks, uploads := q.batch("", true)
	if !maps.Equal(tasks, map[string]string{"c": "PENDING_UPLOAD"}) || !slices.Equal(uploads, []string{"3"}) {
		t.Fatal(tasks, uploads)
	}
	tasks, uploads = q.batch("", false)
	if !maps.Equal(tasks, map[string]string{"a": "WAITING", "c": "PENDING_UPLOAD", "e": "PAUSED"}) || len(uploads) != 0 {
		t.Fatal(tasks, uploads)
	}
	tasks, _ = q.batch("e", false)
	if !maps.Equal(tasks, map[string]string{"e": "PAUSED"}) {
		t.Fatal(tasks)
	}
}
func TestDuplicateVersionsFromLibrary(t *testing.T) {
	db, _ := testRoomLibrary(t)
	if _, err := db.Exec("UPDATE songs SET path='/music/song.mp3?file=1.flac',audioQuality='HQ' WHERE id='z'"); err != nil {
		t.Fatal(err)
	}
	d := downloadDuplicate{ID: "prompt", Count: 3, SongIDs: []string{"z", "gone", "a"}}
	if err := d.loadVersions(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(d.Versions) != 2 || d.Versions[0].label() != "MP3 · HQ · 本地" || !strings.Contains(d.description(), "另有 1 个版本") {
		t.Fatal(d)
	}
}

func TestRetryDownloadsSendsOnlyEligibleTasks(t *testing.T) {
	testRoomLibrary(t)
	writePersonal(t, map[string]any{"download_queue_v1": `[{"id":"pending","status":"PENDING_UPLOAD"},{"id":"busy","status":"PENDING_UPLOAD"},{"id":"new","status":"WAITING"}]`})
	previous := local
	t.Cleanup(func() { local = previous })
	var actions []string
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != downloadsPath {
			t.Fatalf("意外路径 %s", r.URL.Path)
		}
		raw := `{"scheduledTaskIds":["busy"],"scheduledScrapeIds":["s1"],"scrapeUploads":[{"id":"s1"},{"id":"s2"}]}`
		if r.Method == "POST" {
			var body struct{ Action, Value string }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			actions = append(actions, body.Action+"="+body.Value)
			raw = "{}"
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw))}, nil
	})}
	if _, err := changeDownload(t.Context(), "retryUploads", "", ""); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(actions, []string{`startBatch={"pending":"PENDING_UPLOAD"}`, `retryScrapeBatch=["s2"]`}) {
		t.Fatal(actions)
	}
}
