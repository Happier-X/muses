package metadata

import (
	"encoding/json"
	"muses/mygo-client/internal/contract"
	"reflect"
	"testing"
)

func TestSessionTimelineStorage(t *testing.T) {
	playingOnline.call(object{"cmd": "clear"})
	t.Cleanup(func() { playingOnline.call(object{"cmd": "clear"}) })
	url := TrackURI("tx", "{}", "source", "128k")
	playingOnline.call(object{"cmd": "remember", "songs": []contract.Song{
		{Id: "a", Title: "歌曲", SourceType: contract.SourceTypeOnline, Path: url, DurationSec: 12, Lyrics: new("不进入快照")},
		{Id: "bad", SourceType: contract.SourceTypeOnline, Path: "无效"},
		{Id: "other", SourceType: contract.SourceTypeOnline, Path: url},
	}})
	m := object{"cmd": "timeline", "queue": []string{"a", "a", "b", "bad"}, "index": 1, "current": "a", "position": -1, "config": object{"repeatMode": "ONE", "shuffleEnabled": true}}
	patch := obj(step(t, "sessionStore", m))
	snapshot := val(patch, "snapshot")
	var doc object
	if !decode([]byte(snapshot), &doc) || doc["version"] != "1" || doc["positionMs"] != "0" || doc["currentIndex"] != "1" || doc["currentSongId"] != "a" || len(list(doc, "items")) != 4 || !reflect.DeepEqual(doc["items"], doc["originalOrder"]) {
		t.Fatal(snapshot)
	}
	saved := list(doc, "onlineSongs")
	if len(saved) != 1 || val(saved[0], "id") != "a" || val(saved[0], "durationMs") != "12000" || get(saved[0], "lyrics") != nil {
		t.Fatal(saved)
	}
	previous := obj(sessionStore(object{"cmd": "save", "snapshot": doc, "config": m["config"]}))
	if jsJSON(previous["snapshot"]) != jsJSON(doc) || jsJSON(previous["config"]) != patch["config"] {
		t.Fatal(previous, patch)
	}
	if val(step(t, "sessionStore", object{"cmd": "read", "raw": snapshot}), "currentIndex") != "1" {
		t.Fatal(snapshot)
	}
	empty := obj(step(t, "sessionStore", object{"cmd": "timeline", "queue": []string{}, "index": -1, "position": 42}))
	if empty["config"] != nil || !json.Valid([]byte(val(empty, "snapshot"))) {
		t.Fatal(empty)
	}
}

func TestQueueFavoriteReferences(t *testing.T) {
	url := TrackURI("tx", "{}", "source", "")
	got := obj(step(t, "queue", object{"cmd": "onlineFavorites", "ids": []string{"a", "b", "a", "a"}, "references": []string{url, "bad", url, "bad"}}))
	if len(got) != 1 || val(got, "a") != "2" {
		t.Fatal(got)
	}
}

func TestDownloadStepBindings(t *testing.T) {
	bindings := map[string]string{}
	for _, m := range contract.Methods {
		bindings[m.Name] = m.ID()
	}
	run := func(status, name string, args object) any {
		t.Helper()
		return step(t, "binding", object{"binding": bindings["downloadStep"], "arguments": object{"task": object{"status": status, "id": "a"}, "arguments": args, "binding": bindings[name]}})
	}
	if run("COMPLETED", "taskBegin", object{}) != nil || run("PAUSED", "taskError", object{"message": "迟到"}) != nil || run("DOWNLOADING", "taskSavedBytes", object{"bytes": 1, "total": 2}) != nil {
		t.Fatal("已过期的任务发生变化")
	}
	if get(run("WAITING", "taskBegin", object{}), "task", "status") != "PREPARING" {
		t.Fatal("任务没有开始")
	}
	if run("PREPARING", "taskBegin", object{"task": object{}}) != contract.BindingError {
		t.Fatal("不允许覆盖当前任务")
	}
	cached := run("METADATA", "taskCached", object{"path": "a.flac", "hash": "hash", "warnings": []string{}})
	if get(cached, "useEmbedded") != true || get(cached, "task", "localAudioPath") != "a.flac" {
		t.Fatal(cached)
	}
	rejected := run("DOWNLOADING", "taskRejectAudio", object{"message": "试听"})
	if get(rejected, "clearLyrics") != true || get(rejected, "task", "status") != "FAILED" {
		t.Fatal(rejected)
	}
}
