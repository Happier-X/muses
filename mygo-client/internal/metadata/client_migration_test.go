package metadata

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"muses/mygo-client/internal/contract"
)

func TestOnlineExchangeRoundTrip(t *testing.T) {
	var s onlineSession
	original := contract.OnlineTrackRef{Platform: "wy", MusicInfoJson: "{}", SourceId: "来源"}
	actual := original
	actual.Platform = "kg"
	row := object{"id": "song", "title": "标题", "sourceId": "来源", "path": refKey(original), "durationMs": 12345, "lyrics": "旧歌词"}
	input := object{"cmd": "exchange", "restore": []any{row, object{"id": "bad", "path": "https://invalid.test/"}}, "songIds": []any{"song", "bad", "song"}}
	out := as[[]object](s.call(input).(object)["songs"])
	if len(out) != 2 || out[0]["durationMs"] != float64(12345) || out[0]["lyrics"] != nil || len(s.tracks) != 1 || s.tracks["song"].DurationSec != 12 {
		t.Fatal(out)
	}
	s.call(object{"cmd": "replace", "original": original, "resolved": actual})
	if s.tracks["song"].Path != refKey(actual) {
		t.Fatal(s.tracks)
	}
	s.call(input)
	if len(s.refs) != 0 || s.tracks["song"].Path != refKey(original) {
		t.Fatal("快照未撤销上次换源结果")
	}
	s.call(object{"cmd": "clear"})
	if len(s.tracks) > 0 {
		t.Fatal("会话未清理")
	}
}

func TestScriptOrderingAndSync(t *testing.T) {
	base := t.TempDir()
	call := func(m object) any {
		t.Helper()
		m["directory"] = base
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		var out object
		if !decode(Scripts(raw, base), &out) || out["error"] != nil {
			t.Fatal(out)
		}
		return out["value"]
	}
	call(object{"cmd": "save", "id": "mine", "source": "本地改动", "enabled": true})
	active := call(object{"cmd": "active", "includeBuiltins": false, "bundles": []any{object{"id": "builtin", "source": "内置"}}})
	if rows := as[[]object](active); len(rows) != 1 || rows[0]["id"] != "mine" {
		t.Fatal(rows)
	}
	call(object{"cmd": "sync", "baseline": strings.Repeat("a", 64), "selection": object{"sources": true},
		"entries": object{"mine": object{"source": "过期版本"}, "builtin": object{"source": "覆盖"}, "new": object{"source": "新增", "enabled": true}}})
	for id, want := range map[string]string{"mine": "本地改动", "builtin": "内置", "new": "新增"} {
		b, e := os.ReadFile(filepath.Join(base, id+".js"))
		if e != nil || string(b) != want {
			t.Fatal(id, e, string(b))
		}
	}
	plan := reconcileScripts("refresh", []string{"new", "edited", "keep"}, []string{"edited", "keep", "gone"}, []bool{false, true, false})
	if !reflect.DeepEqual(plan, contract.ScriptChanges{Slots: []contract.ScriptSlot{{Index: 0}, {Index: 1}, {Index: 1, Reuse: true}}, Drop: []int32{0, 2}}) {
		t.Fatal(plan)
	}
}

func TestSharedScrapeProfile(t *testing.T) {
	for _, desktop := range []bool{true, false} {
		p := as[contract.ScrapeProfile](hostChains(desktop))
		if (p.Preferences != nil) != desktop || (p.Text[5] == "ITUNES") != desktop || p.Lyrics[0] != "AMLL" || p.Snapshots != "scrape-cover-snapshots" {
			t.Fatal(p)
		}
	}
}

func TestScriptRuntimeReconciliation(t *testing.T) {
	old := func(i int32) contract.ScriptSlot { return contract.ScriptSlot{Index: i, Reuse: true} }
	fresh := func(i int32) contract.ScriptSlot { return contract.ScriptSlot{Index: i} }
	running := []string{"a", "b", "c"}
	for _, tc := range []struct {
		name, mode string
		stored     []string
		same       []bool
		slots      []contract.ScriptSlot
		drop       []int32
	}{
		{"刷新调整顺序", "refresh", []string{"c", "a", "b"}, []bool{true, true, true}, []contract.ScriptSlot{old(2), old(0), old(1)}, []int32{}},
		{"重复登记保持实例和优先级", "register", []string{"b"}, []bool{false, true, false}, []contract.ScriptSlot{old(0), old(1), old(2)}, []int32{}},
		{"增量登记替换旧版本", "register", []string{"a", "x", "a"}, nil, []contract.ScriptSlot{old(1), old(2), fresh(1), fresh(2)}, []int32{0}},
		{"移除指定脚本", "remove", []string{"b"}, []bool{false, true, false}, []contract.ScriptSlot{old(0), old(2)}, []int32{1}},
		{"刷新清空", "refresh", nil, nil, []contract.ScriptSlot{}, []int32{0, 1, 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := reconcileScripts(tc.mode, tc.stored, running, tc.same)
			if !reflect.DeepEqual(got.Slots, tc.slots) || !reflect.DeepEqual(got.Drop, tc.drop) {
				t.Fatal(got)
			}
		})
	}
}
