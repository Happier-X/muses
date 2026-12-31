package metadata

import (
	"reflect"
	"testing"
)

func TestSettleInterruptedBatch(t *testing.T) {
	run := func(m object) object { return obj(step(t, "batchProgress", m)) }
	intent := run(object{"cmd": "intent", "operation": "retryThrottled", "page": "preview", "failed": []string{"a", "b", "c"}})
	if intent["retry"] != true || len(list(intent, "ids")) != 3 {
		t.Fatal(intent)
	}
	current := run(object{"cmd": "settle", "ids": intent["ids"], "outcomes": []string{"done", "unmatched"}, "missing": []string{"d"}, "failed": intent["ids"]})
	if !reflect.DeepEqual(current["failed"], []any{"c"}) || !reflect.DeepEqual(current["missing"], []any{"d", "b"}) {
		t.Fatal(current)
	}
	finish := run(object{"cmd": "complete", "items": []string{"a", "b", "c", "d"}, "results": []object{{"songId": "b", "status": "SUCCESS"}, {"songId": "c", "status": "FAILED"}}, "failed": current["failed"], "missing": current["missing"]})
	if !reflect.DeepEqual(finish["missing"], []any{"d"}) || !reflect.DeepEqual(finish["failed"], []any{"c"}) || len(list(finish, "retained")) != 3 || integer(at(finish, 1, "retained")) != 2 {
		t.Fatal(finish)
	}
}
func TestBoundedWriteSchedule(t *testing.T) {
	types := make([]string, 10001)
	types[1] = "WEBDAV"
	types[3] = "WEBDAV"
	plan := obj(step(t, "writeRun", object{"cmd": "schedule", "types": types}))
	groups := list(plan, "groups")
	if len(list(plan, "snapshots")) != 200 || len(groups) != 5001 {
		t.Fatal(len(groups))
	}
	for _, g := range groups[:len(groups)-1] {
		if n := len(list(g, "items")); n > 2 || n < 1 {
			t.Fatal(g)
		}
	}
	remote := groups[len(groups)-1]
	if integer(get(remote, "limit")) != 1 || integer(at(remote, 0, "items")) != 1 || integer(at(remote, 1, "items")) != 3 {
		t.Fatal(remote)
	}
}
