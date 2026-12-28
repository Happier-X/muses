package metadata

import "testing"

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
	if retry.Resume || retry.Next != "resolve" {
		t.Fatal(retry)
	}
	url["state"], url["url"] = retry, "second"
	if next := downloadAttempt(url).(attemptState); next.Next != "fetch" || next.Resume || !next.Reset {
		t.Fatal(next)
	}
}
