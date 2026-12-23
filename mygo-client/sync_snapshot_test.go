package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSyncRootAndPrivacy(t *testing.T) {
	for _, c := range []syncConfig{
		{"https://account:secret@nas.test/dav/", "a", "safe"},
		{"https://nas.test/dav/", "a", "../Music"},
		{"https://nas.test/dav/", "a", "%2e%2e"},
		{"https://nas.test/dav/", "a", "a//b"},
		{"https://nas.test/dav/?token=x", "a", "Music"},
	} {
		if _, err := c.root(); err == nil {
			t.Fatal("接受非法同步地址")
		}
	}
	u, err := (syncConfig{"https://nas.test/dav/", "account", "MusesSync"}).root()
	if err != nil || u.String() != "https://nas.test/dav/MusesSync/" {
		t.Fatal(u, err)
	}
	for _, v := range []string{"file:///local", "content://private", "https://host/art?token=foo", "http://user:pass@host/art", "https://host/art#private"} {
		if syncCover(&v) != nil {
			t.Fatal("未过滤私有封面")
		}
	}
	a, b := "first", "second"
	source := syncSource{URL: "https://nas.test/music", Username: &a}
	key := source.key()
	source.Username = &b
	if key == source.key() {
		t.Fatal("同一服务器的不同账号被合并")
	}
}
func TestSyncRejectsRedirect(t *testing.T) {
	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("不应向重定向目标发送请求") }))
	defer dest.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, dest.URL, 307) }))
	defer origin.Close()
	u, _ := (syncConfig{origin.URL, "account", "safe"}).root()
	dav := syncDAV{u, "account", []byte("example")}
	if _, err := dav.list(context.Background()); err == nil {
		t.Fatal("未拒绝重定向")
	}
}
func TestSyncLegacySelection(t *testing.T) {
	for _, a := range []bool{false, true} {
		for _, b := range []bool{false, true} {
			raw, _ := json.Marshal(map[string]bool{"sources": a, "scripts": b})
			sel, err := syncSelection(raw)
			if err != nil || sel.Sources != (a && b) || !sel.History || !sel.Stats || !sel.Preferences {
				t.Fatal(sel, err)
			}
		}
	}
}
func TestSyncSnapshotsAndConflicts(t *testing.T) {
	const old = "10000000-0000-0000-0000-000000000000"
	const fresh = "20000000-0000-0000-0000-000000000000"
	now := time.Now().UnixMilli()
	sel := webdavSyncSelection{true, true, true, true}
	const key = "mini_player_lyrics_enabled"
	prev := stampFields(map[string]any{key: false}, nil, now-1, old)
	a := syncSnapshot{Version: 1, DeviceID: old, UpdatedAt: now, Preferences: stampFields(map[string]any{key: false}, prev, now, old)}
	b := syncSnapshot{Version: 1, DeviceID: fresh, UpdatedAt: now, Preferences: stampFields(map[string]any{key: true}, nil, now-1, fresh)}
	b.Stats.TotalPlayCount = 9
	b.History = []syncHistory{{SongID: "song", PlayedAt: now}}
	b.Scripts = stampFields(map[string]syncScript{"s": {ID: "s", Source: "example"}}, nil, now, fresh)
	out := mergeSync(a, syncSnapshot{}, []syncSnapshot{b}, sel)
	if out.Preferences[key].Value != true || out.Preferences[key].ChangedAt != now-1 || out.Stats.TotalPlayCount != 0 {
		t.Fatal(out)
	}
	for _, item := range []string{"preferences", "sources", "history", "stats"} {
		limited := sel
		switch item {
		case "preferences":
			limited.Preferences = false
		case "sources":
			limited.Sources = false
		case "history":
			limited.History = false
		case "stats":
			limited.Stats = false
		}
		merged := mergeSync(a, syncSnapshot{}, []syncSnapshot{b}, limited)
		if len(merged.Preferences) > 0 != limited.Preferences || len(merged.Scripts) > 0 != limited.Sources || len(merged.History) > 0 != limited.History {
			t.Fatal(item)
		}
	}
	invalid := []syncSnapshot{
		{Version: 2, DeviceID: old},
		{Version: 1, DeviceID: old, UpdatedAt: now + 300001},
		{Version: 1, DeviceID: old, Stats: syncStats{TotalPlayCount: -1}},
		{Version: 1, DeviceID: old, Preferences: stampFields(map[string]any{"credential.private": "x"}, nil, now, old)},
		{Version: 1, DeviceID: old, Scripts: stampFields(map[string]syncScript{"../invalid": {}}, nil, now, old)},
		{Version: 1, DeviceID: old, History: []syncHistory{{SongID: "a", PlayedAt: 4102444800000}}},
		{Version: 1, DeviceID: old, Tracks: []syncTrack{{Online: true, ID: "online:1", Path: "file:///private"}}},
	}
	for i, s := range invalid {
		if s.validate(old, now) == nil {
			t.Fatal("接受无效快照", i)
		}
	}
	if err := out.validate(old, now); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(out)
	if strings.Contains(string(body), `"tracks":null`) || strings.Contains(string(body), `"songs":null`) {
		t.Fatal("旧客户端不能读取空值")
	}
}
