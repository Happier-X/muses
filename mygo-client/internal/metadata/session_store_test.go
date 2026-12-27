package metadata

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestPlaybackModesSurviveRestart(t *testing.T) {
	for _, repeat := range []string{"ALL", "ONE"} {
		for _, shuffle := range []bool{true, false} {
			config := object{"repeatMode": repeat, "shuffleEnabled": shuffle}
			patch := obj(sessionStore(object{"cmd": "save", "config": config}))
			if _, ok := patch["snapshot"]; ok {
				t.Fatal("切换模式不应改写队列快照")
			}
			raw, err := json.Marshal(patch["config"])
			if err != nil {
				t.Fatal(err)
			}
			got := obj(sessionStore(object{"cmd": "config", "raw": string(raw)}))
			if got["repeatMode"] != repeat || got["shuffleEnabled"] != shuffle {
				t.Fatalf("播放模式恢复错误，写入 %v，读到 %v", config, got)
			}
		}
	}
}

func TestQueueEditsRejectStaleTasks(t *testing.T) {
	plan := object{"queue": []any{"a"}, "selected": []any{"id"}, "add": []any{"id"}}
	task := object{"id": "a", "track": object{"id": "old"}, "status": "COMPLETED"}
	m := object{"cmd": "favorites", "plan": plan, "queue": []any{task}, "favorites": []any{
		object{"liked": false, "track": object{"id": "id"}}, object{"liked": true, "track": object{"id": "id"}},
	}}
	result := obj(planQueueEdit(m))
	added := result["add"].([]object)
	if len(added) != 1 || added[0]["source"] != 1 || added[0]["quality"] != "320k" || get(result, "accepted", val(added[0], "id")) != "WAITING" {
		t.Fatal(result)
	}
	task["status"] = "DOWNLOADING"
	next := obj(downloadControl(object{"cmd": "commit", "queue": []any{task}, "previous": "a", "id": "old"}))
	if next["index"] != nil {
		t.Fatal(next)
	}
	plan["queue"] = []any{"stale"}
	if planQueueEdit(m) != nil {
		t.Fatal("不应接收过期的任务列表")
	}
}
func TestReviewSequenceAndQueue(t *testing.T) {
	if reviewSession(object{"cmd": "complete", "sequence": 1, "expected": 2, "current": true}) != nil {
		t.Fatal("旧结果覆盖新选择")
	}
	var result struct {
		Items []string
		Next  string
	}
	data := Dispatch([]byte(`{"action":"workflow","stage":"reviewSession","cmd":"queue","operation":"advance","items":["a","b","a"],"id":"a"}`))
	if json.Unmarshal(data, &result) != nil || result.Next != "b" || !slices.Equal(result.Items, []string{"b"}) {
		t.Fatal(string(data))
	}
}
func TestSessionRemovalPreservesPositionAndData(t *testing.T) {
	m := object{"cmd": "remove", "raw": `{"items":[{"songId":"a"},{"songId":"b"}],"currentSongId":"b","positionMs":"987","currentIndex":"1","onlineSongs":[]}`, "ids": []any{"a"}}
	snapshot := obj(sessionStore(m), "snapshot")
	if snapshot["currentSongId"] != "b" || snapshot["positionMs"] != "987" || snapshot["currentIndex"] != "0" {
		t.Fatal(snapshot)
	}
	m["ids"] = []any{"a", "b"}
	if get(sessionStore(m), "clear") != true {
		t.Fatal("空队列应清除快照")
	}
	m["raw"] = "{}oops"
	if sessionStore(m) != nil {
		t.Fatal("损坏快照不能覆盖原记录")
	}
}
func TestDownloadChecks(t *testing.T) {
	if downloadControl(object{"cmd": "integrity", "valid": true, "hash": "changed", "expected": "original"}) == nil {
		t.Fatal("误接受变更过的文件")
	}
	if get(downloadAction(object{"operation": "retryScrapeBatch", "value": "[1]"}), "error") == nil {
		t.Fatal("批次类型错误")
	}
	if get(downloadAction(object{"operation": "quality", "id": "a", "value": "320k"}), "quality") != "320k" {
		t.Fatal("应接受已知音质")
	}
	if sourcePlan(object{"cmd": "confirm", "expected": "a", "token": "a", "expired": true}) == nil {
		t.Fatal("过期导入")
	}
}
