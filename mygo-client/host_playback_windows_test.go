package main

import (
	"muses/mygo-client/internal/contract"
	workflow "muses/mygo-client/internal/metadata"
	"path/filepath"
	"testing"
)

func TestHostPlaybackPriorities(t *testing.T) {
	path := filepath.Join(t.TempDir(), "muses.db")
	run := func(q repositoryRequest) any {
		t.Helper()
		v, err := q.execute(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, id := range []string{"a", "b"} {
		song := contract.Song{Id: id, SourceId: "l", SourceType: "LOCAL", Title: id, Path: "/music/" + id, Lyrics: new("本地歌词"), DurationMs: 1222}
		run(repositoryRequest{Cmd: "saveSong", Song: &song})
	}
	url := workflow.TrackURI("tx", "{}", "source", "128k")
	quality := workflow.TrackURI("tx", "{}", "source", "320k")
	q := repositoryRequest{Cmd: "playback", IDs: []string{"z", "a", "b", "c", "b", "d"}, Online: map[string]string{"a": url, "d": url}, Saved: map[string]string{"a": url, "b": url, "c": url}, Quality: "320k"}
	got := run(q).([]contract.PlaybackChoice)
	if len(got) != 5 || got[0].Local != nil || got[0].Saved || got[0].Path == nil || *got[0].Path != quality || !got[2].Saved || got[2].ID != "c" || got[4].ID != "d" {
		t.Fatal(got)
	}
	for _, i := range []int{1, 3} {
		song := got[i].Local
		if song == nil || song.Id != "b" || song.Lyrics != nil || song.DurationMs != 1222 {
			t.Fatal(song)
		}
	}
	q.Restore = true
	got = run(q).([]contract.PlaybackChoice)
	if len(got) != 4 || got[0].Local == nil || got[0].Local.Id != "a" || got[3].ID != "d" || got[3].Path != nil {
		t.Fatal(got)
	}
	if song := run(repositoryRequest{Cmd: "song", ID: "b"}).(contract.Song); song.Lyrics == nil || *song.Lyrics != "本地歌词" {
		t.Fatal("精简播放读取不应修改曲库")
	}
}
