package metadata

import (
	"encoding/json"
	"strconv"
	"testing"
)

func TestNegativeCacheLifecycle(t *testing.T) {
	scope := t.Name()
	defer memo(object{"scope": scope, "cmd": "clear"})
	call := func(cmd string, id int, key string, now int) any {
		return negativeCache(object{"scope": scope, "cmd": cmd, "id": strconv.Itoa(id), "query": key, "now": json.Number(strconv.Itoa(now))})
	}
	for i := range 256 {
		call("miss", i, "a", 0)
	}
	if call("size", 0, "", 0) != 256 {
		t.Fatal("缓存未按容量填满")
	}
	call("miss", 256, "a", 0)
	if call("blocked", 0, "a", 0) != false || call("blocked", 1, "a", 0) != true {
		t.Fatal("首次淘汰顺序错误")
	}
	call("miss", 257, "a", 0)
	if call("blocked", 2, "a", 0) != false || call("blocked", 1, "a", 0) != true {
		t.Fatal("读取未刷新顺序")
	}
	call("miss", 1, "b", 10)
	if call("size", 0, "", 0) != 256 || call("blocked", 1, "a", 10) != false {
		t.Fatal("覆写未替换原查询")
	}
	if call("blocked", 1, "b", 2700009) != true || call("blocked", 1, "b", 2700010) != false {
		t.Fatal("缓存过期边界错误")
	}
	call("remove", 1, "", 0)
	if call("blocked", 1, "b", 11) != false {
		t.Fatal("手动重试未清除记录")
	}
	for q, key := range map[textItemKey]string{
		{" Love Story ", "", "  "}: `["Love Story","",""]`,
		{" Title ", " A ", ""}:     `["Title","A",""]`,
	} {
		if got := (textItem{Title: q.title, Artist: q.artist, Album: q.album}).cacheKey(); got != key {
			t.Errorf("得到 %s，期望 %s", got, key)
		}
	}
}

type textItemKey struct{ title, artist, album string }

func TestProviderRequestPolicies(t *testing.T) {
	for header, want := range map[string]any{"2": int64(2000), "0": int64(0), "": nil, "Tue, 14 Nov 2023 22:13:25 GMT": int64(5000)} {
		if got := retryAfter(header, 1700000000000); got != want {
			t.Errorf("%q 得到 %v", header, got)
		}
	}
	for _, c := range []struct {
		cmd, raw, seconds      string
		connect, read, timeout int
	}{
		{"lyrics", "", "", 15000, 20000, 0}, {"lyrics", "", "12", 15000, 12000, 0},
		{"scrape", "", "", 10000, 10000, 15000}, {"script", "{}", "", 10000, 20000, 20000},
		{"script", `{"timeout":3500}`, "", 3500, 3500, 3500},
	} {
		plan := obj(requestPlan(object{"cmd": c.cmd, "raw": c.raw, "seconds": c.seconds}))
		raw, err := json.Marshal(plan)
		if err != nil || !decode(raw, &plan) {
			t.Fatal("请求计划无法序列化")
		}
		if integer(plan["connect"]) != c.connect || integer(plan["read"]) != c.read || integer(plan["timeout"]) != c.timeout {
			t.Errorf("%+v 得到 %v", c, plan)
		}
	}
	if got := artwork("https://a.com/100x100bb.jpg?fallback=200x200bb.jpg"); got != "https://a.com/600x600bb.jpg?fallback=200x200bb.jpg" {
		t.Error(got)
	}
	if u := lrcURL(object{"base": "https://host/", "title": " A +*~ ", "artist": "B & C"}); u != "https://host/lyrics?title=A%20%2B*%7E&artist=B%20%26%20C&album=" {
		t.Error(u)
	}
}

func TestPlatformTrackFields(t *testing.T) {
	for _, c := range []struct{ source, fields, id, song string }{
		{"kg", `{"hash":"h","songmid":"m"}`, "h", ""},
		{"mg", `{"copyrightId":"c","id":12}`, "c", ""},
		{"kw", `{"songmid":"null","songId":"k"}`, "k", ""},
		{"wy", `{"songmid":9007199254740993}`, "9007199254740993", ""},
		{"wy", `{"songmid":"bad"}`, "", ""},
		{"tx", `{"mid":"m","songid":"001"}`, "m", "1"},
	} {
		r := request{Source: c.source}
		data, _ := json.Marshal(object{"ref": object{"platform": c.source, "musicInfoJson": c.fields}})
		if !decode(data, &r) {
			t.Fatal("曲目引用解码失败")
		}
		r.resolveTrack()
		if r.Value != c.id || r.SongID != c.song {
			t.Errorf("%s 得到 %q/%q", c.source, r.Value, r.SongID)
		}
	}
}

func TestCatalogCachePolicy(t *testing.T) {
	r := request{Source: "mb", Title: "曲名", Session: t.Name(), Now: 100, Stage: "lookup"}
	defer memo(object{"cmd": "clear", "scope": "catalog:mb:" + r.Session})
	missed := func() bool { return obj(r.catalogSearch(nil))["url"] != nil }
	if !missed() {
		t.Fatal("首次请求未发出")
	}
	r.Stage = "search"
	if r.catalogSearch(object{}) != nil {
		t.Fatal("不应接受无效响应")
	}
	r.Stage = "lookup"
	if !missed() {
		t.Fatal("错误响应污染缓存")
	}
	r.Stage = "search"
	r.catalogSearch(object{"recordings": []any{}})
	r.Stage = "lookup"
	r.Now += 299999
	if missed() {
		t.Fatal("五分钟内应复用搜索结果")
	}
	r.Diagnosing = true
	if !missed() {
		t.Fatal("诊断请求必须绕过 MusicBrainz 缓存")
	}
	r.Diagnosing = false
	r.Now++
	if !missed() {
		t.Fatal("过期后应重新搜索")
	}
}

func TestCatalogRequestBudget(t *testing.T) {
	var times []any
	for range 50 {
		times = catalogBudget(object{"times": times, "now": json.Number("1")}).([]any)
	}
	raw, _ := json.Marshal(times)
	if !decode(raw, &times) {
		t.Fatal("无法读取请求记录")
	}
	if catalogBudget(object{"times": times, "now": json.Number("300000")}) != nil {
		t.Fatal("五分钟内不应允许第 51 次请求")
	}
	if len(catalogBudget(object{"times": times, "now": json.Number("300001")}).([]any)) != 1 {
		t.Fatal("过期记录未移除")
	}
}
