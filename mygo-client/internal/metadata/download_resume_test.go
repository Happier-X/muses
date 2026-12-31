package metadata

import "testing"

func TestDownloadDestinationBeforeSave(t *testing.T) {
	preferred := object{"kind": "WEBDAV", "sourceId": "remote", "label": "远程"}
	configured := object{"kind": "LOCAL", "sourceId": "local", "label": "本地"}
	remote := object{"id": "remote", "type": "WEBDAV"}
	local := object{"id": "local", "type": "LOCAL"}
	for _, tc := range []struct {
		sources []any
		kind    string
		changed bool
	}{
		{[]any{local, remote}, "WEBDAV", false},
		{[]any{local}, "LOCAL", true},
		{[]any{}, "DEVICE", true},
	} {
		v := downloadWork(object{"cmd": "destination", "task": object{"target": preferred}, "configured": configured, "sources": tc.sources})
		if val(v, "target", "kind") != tc.kind || get(v, "upload") != (tc.kind == "WEBDAV") || (get(v, "warning") != nil) != tc.changed {
			t.Fatalf("%+v: %v", tc, v)
		}
	}
}

func TestDownloadReplacementQuality(t *testing.T) {
	q := object{"cmd": "enqueue", "status": "COMPLETED", "exists": true, "previous": "320k"}
	for _, quality := range []string{"128k", "320k", "未知", "flac"} {
		q["quality"] = quality
		if (queueFlow(q) == nil) != (quality == "flac") {
			t.Fatal(quality)
		}
	}
	q["quality"], q["exists"] = "128k", false
	if queueFlow(q) != nil {
		t.Fatal("文件已删除时允许重新下载")
	}
	q["status"] = "WAITING"
	if queueFlow(q) == nil {
		t.Fatal("等待中的任务不能被替换")
	}
}

func TestDownloadResumeDecision(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		previous, actual      any
		token, multi, started bool
		index, level          int32
		resume, reset         bool
	}{
		{"同档位续传", "320k", "320k", true, true, false, 0, 0, true, false},
		{"无校验标记", "320k", "320k", false, false, false, 0, 0, false, false},
		{"实际音质降档", "320k", "128k", true, false, false, 0, 0, false, true},
		{"旧档位未知", nil, "320k", true, false, false, 0, 0, false, true},
		{"两次档位均未知", nil, nil, true, false, false, 0, 0, false, true},
		{"更换平台", "320k", "320k", true, true, false, 1, 0, false, true},
		{"跨档位候选", "128k", "128k", true, true, false, 0, 1, false, true},
		{"试听后重试", "320k", "320k", true, false, true, 0, 0, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := attemptState{Levels: []string{"320k", "128k"}, Count: 2, Multi: tc.multi, Started: tc.started, Index: tc.index, Level: tc.level}
			got := downloadAttempt(object{"event": "url", "state": state, "url": "https://example.invalid/sample", "actual": tc.actual, "previous": tc.previous, "resumable": tc.token}).(attemptState)
			if got.Next != "fetch" || got.Resume != tc.resume || got.Reset != tc.reset {
				t.Fatal(got)
			}
		})
	}
}

func TestResumeDoesNotSurvivePreview(t *testing.T) {
	state := attemptState{Levels: []string{"320k"}, Count: 1}
	url := object{"event": "url", "state": state, "url": "first", "actual": "320k", "previous": "320k", "resumable": true}
	first := downloadAttempt(url).(attemptState)
	if !first.Resume {
		t.Fatal(first)
	}
	retry := downloadAttempt(object{"event": "unavailable", "state": first, "truncated": true, "retry": true}).(attemptState)
	if retry.Resume || !retry.RejectUrl || retry.Next != "resolve" {
		t.Fatal(retry)
	}
	url["state"], url["url"] = retry, "second"
	if next := downloadAttempt(url).(attemptState); next.Next != "fetch" || next.RejectUrl || next.Resume || !next.Reset {
		t.Fatal(next)
	}
}
