package metadata

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScriptManifest(t *testing.T) {
	entries, err := ScriptManifest("\ufeff# 清单\r\nfirst\ta.js\thttps://example.test\r\nsecond\tb.js\n")
	if err != nil || len(entries) != 2 || entries[0].URL != "https://example.test" || entries[1].File != "b.js" {
		t.Fatal(entries, err)
	}
	for _, bad := range []string{"x", "x\t../a.js", "x\ta.js\turl\textra", "x\ta.js\nx\tb.js"} {
		if _, err := ScriptManifest(bad); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestUpdateCandidateValidation(t *testing.T) {
	code, ok := sanitizeBuiltin("builtin-xigua", "var HYW_ENABLE = true;\nvar HYW_CARD_KEY = 'secret';")
	if !ok || strings.Contains(code, "secret") || !strings.Contains(code, "HYW_ENABLE = false") {
		t.Fatal(code)
	}
	if _, ok := sanitizeBuiltin("builtin-xigua", "var HYW_ENABLE = true;"); ok {
		t.Fatal("配置不完整")
	}
	if _, ok := sanitizeBuiltin("other", "需要卡密"); ok {
		t.Fatal("不应接受需要卡密的音源")
	}
	limit := strings.Repeat("🎵", 500000)
	if !validUpdateSize(limit) || validUpdateSize(limit+"a") || validUpdateSize("") {
		t.Fatal("脚本长度边界错误")
	}
}

func TestUpdateAfterValidation(t *testing.T) {
	const old = "/** @name 测试音源 v1.0 */"
	const next = "/** @name 测试音源 v2.0 */"
	for _, action := range []string{"save", "delete", "toggle", "invalid", "http"} {
		t.Run(action, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "scripts")
			run := func(r storeRequest) any {
				t.Helper()
				r.Directory = dir
				v, err := r.run()
				if err != nil {
					t.Fatal(err)
				}
				return v
			}
			initial := scriptFile{ID: "builtin", Source: old}
			prepare := storeRequest{Cmd: "prepare", Bundles: []scriptFile{initial}}
			index := run(prepare).(map[string]string)
			marker := filepath.Join(dir, "builtin.bundled")
			if err := os.WriteFile(marker, []byte("1"), 0600); err != nil {
				t.Fatal(err)
			}
			run(prepare)
			step := &updateProgress{Next: "candidate", URL: "https://example.test/a.js", updateState: updateState{Attempt: 1000}}
			r := storeRequest{Cmd: "poll", Index: index, Step: step, Raw: next, StatusCode: 200}
			if action == "http" {
				r.StatusCode = 503
			}
			reply := run(r).(object)
			if action == "http" {
				if reply["ok"] != false || reply["script"] != nil {
					t.Fatal(reply)
				}
				return
			}
			if reply["script"] != next {
				t.Fatal(reply)
			}
			cursor, _ := json.Marshal(reply["cursor"])
			if strings.Contains(string(cursor), "测试音源") {
				t.Fatal("游标携带正文")
			}
			if action == "invalid" {
				r.Raw = "未校验内容"
			} else {
				run(storeRequest{Cmd: action, scriptFile: scriptFile{ID: "builtin", Source: "编辑"}})
			}
			result := run(r).(object)
			if result["refresh"] != (action == "toggle") || result["ok"] != (action != "invalid") {
				t.Fatal(result)
			}
			run(prepare)
			row := run(storeRequest{Cmd: "get", scriptFile: scriptFile{ID: "builtin"}}).(object)
			switch action {
			case "delete":
				if row != nil {
					t.Fatal(row)
				}
			case "save":
				if row["source"] != "编辑" {
					t.Fatal(row)
				}
			case "toggle":
				if row["source"] != next || row["enabled"] != false {
					t.Fatal(row)
				}
			case "invalid":
				if row["source"] != old {
					t.Fatal(row)
				}
			}
		})
	}
}

func packagedScriptFixture(t testing.TB) (string, []byte, []byte) {
	t.Helper()
	dir := filepath.Join("..", "..", "..", "core", "lxsdk", "src", "jvmShared", "resources", "lxscripts")
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	entries, err := ScriptManifest(read("index.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	r := storeRequest{Cmd: "prepare", Directory: root}
	for _, e := range entries {
		r.Bundles = append(r.Bundles, scriptFile{ID: e.ID, Source: read(e.File), SourceURL: &e.URL})
	}
	index, err := r.run()
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(index)
	if len(raw) > 4096 || len(index.(map[string]string)) == 0 {
		t.Fatalf("索引异常 %d", len(raw))
	}
	list, _ := json.Marshal(object{"directory": root, "cmd": "list"})
	get, _ := json.Marshal(object{"directory": root, "cmd": "get", "id": "builtin-stable"})
	t.Logf("随包脚本 %d 份，索引 %d 字节", len(entries), len(raw))
	return root, list, get
}

func TestPackagedScriptIndex(t *testing.T) {
	root, list, get := packagedScriptFixture(t)
	all, one := Scripts(list, root), Scripts(get, root)
	var result object
	if !decode(one, &result) || val(result, "value", "id") != "builtin-stable" || len(one) >= len(all) {
		t.Fatal("按编号查询失败")
	}
	t.Logf("列表响应 %d 字节，单项响应 %d 字节", len(all), len(one))
}

func BenchmarkStoredScriptLookup(b *testing.B) {
	root, list, get := packagedScriptFixture(b)
	for _, tc := range []struct {
		name string
		data []byte
	}{{"整表", list}, {"单项", get}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				Scripts(tc.data, root)
			}
		})
	}
}
