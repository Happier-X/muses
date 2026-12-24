package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const firstDevice = "12345678-aaaa-aaaa-aaaa-000000000001"
const nextDevice = "12345678-bbbb-bbbb-bbbb-000000000002"

type testSyncCloud struct {
	sync.Mutex
	docs                map[string][]byte
	puts                int
	fail, corrupt, hide bool
	onPut               func()
}

func newSyncCloud(t *testing.T) (*testSyncCloud, syncDAV) {
	c := &testSyncCloud{docs: map[string][]byte{}}
	server := httptest.NewServer(c)
	t.Cleanup(server.Close)
	root, err := (syncConfig{server.URL + "/dav/", "test", "MusesSync"}).root()
	if err != nil {
		t.Fatal(err)
	}
	return c, syncDAV{root, "test", []byte("test-sync")}
}
func (c *testSyncCloud) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.Lock()
	defer c.Unlock()
	user, pw, _ := r.BasicAuth()
	if user != "test" || pw != "test-sync" {
		w.WriteHeader(401)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/dav/MusesSync/")
	switch r.Method {
	case "MKCOL":
		w.WriteHeader(405)
	case "PROPFIND":
		if r.Header.Get("Depth") != "1" {
			w.WriteHeader(400)
			return
		}
		w.WriteHeader(207)
		fmt.Fprint(w, `<d:multistatus xmlns:d="DAV:">`)
		if !c.hide {
			for k := range c.docs {
				fmt.Fprintf(w, "<d:response><d:href>%s</d:href></d:response>", k)
			}
		}
		fmt.Fprintf(w, "<d:response><d:href>https://else.invalid/dav/MusesSync/device-%s.json</d:href></d:response></d:multistatus>", nextDevice)
	case "GET":
		raw, ok := c.docs[name]
		if !ok {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("ETag", `"current"`)
		w.Write(raw)
	case "PUT":
		_, exists := c.docs[name]
		if c.fail || exists && r.Header.Get("If-Match") != `"current"` || !exists && r.Header.Get("If-None-Match") != "*" {
			w.WriteHeader(412)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		if c.corrupt {
			raw = append(raw, ' ')
		}
		c.docs[name] = raw
		c.puts++
		if c.onPut != nil {
			c.onPut()
		}
		w.WriteHeader(201)
	default:
		w.WriteHeader(400)
	}
}

func checkEngineSync(t *testing.T, ctx context.Context) {
	t.Helper()
	cloud, d := newSyncCloud(t)
	initial, err := requestDataSync(ctx, nil)
	if err != nil || !initial.Selection.History || initial.Config.Directory != "MusesSync" {
		t.Fatal(initial, err)
	}
	for _, enabled := range []bool{false, true} {
		result, e := requestDataSync(ctx, map[string]any{"action": "select", "content": "sources", "enabled": enabled})
		if e != nil || result.Selection.Sources != enabled {
			t.Fatal(result, e)
		}
		saved, e := requestDataSync(ctx, nil)
		if e != nil || saved.Selection.Sources != enabled {
			t.Fatal(saved, e)
		}
	}
	for i := 0; i < 2; i++ {
		password := "test-sync"
		if i > 0 {
			if _, err := requestDataSync(ctx, map[string]any{"action": "test", "url": "http://other.invalid/", "username": "test", "directory": "MusesSync"}); err == nil {
				t.Fatal("更换服务器后复用旧口令")
			}
			password = ""
		}
		result, err := requestDataSync(ctx, map[string]any{"action": "sync", "url": "http://" + d.root.Host + "/dav/", "username": "test", "directory": "MusesSync", "password": password})
		if err != nil || !result.Busy {
			t.Fatal(result, err)
		}
		for result.Busy {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(80 * time.Millisecond):
			}
			result, err = requestDataSync(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
		}
		if !strings.HasPrefix(result.Status, "同步完成") || result.LastSync <= 0 {
			t.Fatal(result)
		}
	}
	cloud.Lock()
	defer cloud.Unlock()
	if len(cloud.docs) != 1 || cloud.puts != 2 {
		t.Fatal("设备文件错误")
	}
	for _, raw := range cloud.docs {
		var got syncSnapshot
		if err := json.Unmarshal(raw, &got); err != nil || got.Stats.TotalListenMs != 1857 || got.Preferences["online_preferred_quality"].Value != "flac" || strings.Contains(string(raw), "test-sync") {
			t.Fatal(err, got.Stats.TotalListenMs, len(got.Preferences))
		}
	}
}

type testDevice struct {
	syncCapture
	patch map[string]any
}

func (d *testDevice) capture(context.Context, string, webdavSyncSelection) (syncCapture, error) {
	raw, err := json.Marshal(d.syncCapture)
	if err != nil {
		return syncCapture{}, err
	}
	var snapshot syncCapture
	err = json.Unmarshal(raw, &snapshot)
	return snapshot, err
}
func (d *testDevice) apply(_ context.Context, in map[string]any) error {
	d.patch = in
	out := in["snapshot"].(syncSnapshot)
	d.Baseline = &out
	if v, ok := in["preferences"]; ok {
		d.Preferences = v.(map[string]any)
	}
	if v, ok := in["history"]; ok {
		d.History = v.([]syncHistory)
	}
	if v, ok := in["scripts"]; ok {
		if d.Scripts == nil {
			d.Scripts = map[string]syncScript{}
		}
		for k, s := range v.(map[string]syncScript) {
			d.Scripts[k] = s
		}
	}
	return nil
}
func TestSyncTwoDevices(t *testing.T) {
	db, _ := testRoomLibrary(t)
	cloud, d := newSyncCloud(t)
	now := time.Now().UnixMilli()
	all := webdavSyncSelection{true, true, true, true}
	a, b := &testDevice{}, &testDevice{}
	a.Preferences = map[string]any{"online_preferred_quality": "flac"}
	a.Scripts = map[string]syncScript{"new": {ID: "new", Source: "example", Enabled: true}}
	a.Stats.TotalPlayCount = 7
	b.Stats.TotalPlayCount = 2
	private := "file:///private"
	a.History = []syncHistory{{SongID: "a", Title: "本地", CoverURI: &private, PlayedAt: now}, {SongID: "old", PlayedAt: 1}}
	if _, err := db.Exec("UPDATE sources SET username='user',url='https://nas.test/music' WHERE id='w'"); err != nil {
		t.Fatal(err)
	}
	run := func(id string, device *testDevice, sel webdavSyncSelection) error {
		return runDataSync(t.Context(), d, id, sel, device, func(string) {})
	}
	cloud.onPut = func() {
		if _, err := db.Exec("UPDATE sources SET name='新编辑',updatedAt=100 WHERE id='w'"); err != nil {
			t.Error(err)
		}
	}
	if err := run(firstDevice, a, all); err != nil {
		t.Fatal(err)
	}
	cloud.Lock()
	cloud.onPut = nil
	cloud.Unlock()
	var name string
	if err := db.QueryRow("SELECT name FROM sources WHERE id='w'").Scan(&name); err != nil || name != "新编辑" {
		t.Fatal(name, err)
	}
	if len(a.Baseline.Tracks) != 0 || len(a.History) != 1 || a.History[0].CoverURI != nil {
		t.Fatal("隐私过滤或保留期错误")
	}
	for i := 0; i < 2; i++ {
		if err := run(nextDevice, b, all); err != nil {
			t.Fatal(err)
		}
		if err := run(firstDevice, a, all); err != nil {
			t.Fatal(err)
		}
		if got := b.patch["remote"].(map[string]syncStats); len(got) != 1 || got[firstDevice].TotalPlayCount != 7 || b.Baseline.Stats.TotalPlayCount != 2 {
			t.Fatal("重复统计")
		}
		if len(b.History) != 1 || b.Scripts["new"].Source != "example" || b.Preferences["online_preferred_quality"] != "flac" {
			t.Fatal("未同步所选类别")
		}
	}
	limited := webdavSyncSelection{History: true}
	a.Preferences["online_preferred_quality"] = "128k"
	a.Stats.TotalPlayCount = 11
	if err := run(firstDevice, a, limited); err != nil {
		t.Fatal(err)
	}
	if a.Baseline.Preferences["online_preferred_quality"].Value != "flac" || a.Baseline.Stats.TotalPlayCount != 7 || len(a.Baseline.Scripts) != 1 || a.patch["remote"] != nil || a.patch["scripts"] != nil || a.patch["preferences"] != nil {
		t.Fatal("改写已关闭的类别")
	}
	if err := run(firstDevice, a, webdavSyncSelection{}); err == nil {
		t.Fatal("未选类别")
	}
	cloud.Lock()
	cloud.hide = true
	cloud.Unlock()
	if err := run(firstDevice, a, all); err != nil {
		t.Fatal(err)
	}
	if a.Baseline.Stats.TotalPlayCount != 11 {
		t.Fatal("重新启用失败")
	}
	for _, fail := range []bool{true, false} {
		cloud.Lock()
		cloud.fail = fail
		cloud.corrupt = !fail
		cloud.Unlock()
		a.patch = nil
		if err := run(firstDevice, a, all); err == nil || a.patch != nil {
			t.Fatal("上传异常仍写入本地")
		}
	}
}

func TestSyncInvalidRemoteStopsBeforePublishing(t *testing.T) {
	cloud, d := newSyncCloud(t)
	cloud.Lock()
	cloud.docs["device-"+nextDevice+".json"] = []byte(fmt.Sprintf(`{"version":1,"deviceId":"%s","updatedAt":4102444800000}`, nextDevice))
	cloud.Unlock()
	device := &testDevice{}
	err := runDataSync(t.Context(), d, firstDevice, webdavSyncSelection{History: true}, device, func(string) {})
	cloud.Lock()
	defer cloud.Unlock()
	if err == nil || cloud.puts != 0 || device.patch != nil {
		t.Fatal("拒绝异常同步数据之前发生了写入")
	}
}

func TestSyncRemapAndProtectLocalTags(t *testing.T) {
	db, _ := testRoomLibrary(t)
	if _, err := db.Exec("UPDATE sources SET url='https://music.test/dav',username='test',path='/folder' WHERE id='w'"); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	sel := webdavSyncSelection{true, true, true, true}
	now := time.Now().UnixMilli()
	s := syncSnapshot{DeviceID: firstDevice, Version: 1, UpdatedAt: now}
	captured, err := exportSyncLibrary(ctx, &s, syncSnapshot{}, sel)
	if err != nil {
		t.Fatal(err)
	}
	key := captured["w"].export().ID
	path := "https://music.test/dav/folder/song.mp3"
	exported := stableSongID(key, path)
	local := stableSongID("w", path)
	s.Tracks = []syncTrack{{ID: exported, SourceID: key, Path: path, Title: "远端"}}
	s.History = []syncHistory{{SongID: exported, PlayedAt: now}}
	if err := s.validate(firstDevice, now); err != nil {
		t.Fatal(err)
	}
	ids, err := importSyncLibrary(ctx, captured, s, nil, sel)
	if err != nil || ids[exported] != local {
		t.Fatal(err, ids)
	}
	if _, err = db.Exec("UPDATE songs SET title='手工修正' WHERE id=?", local); err != nil {
		t.Fatal(err)
	}
	captured, err = exportSyncLibrary(ctx, &s, s, sel)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = importSyncLibrary(ctx, captured, s, nil, sel); err != nil {
		t.Fatal(err)
	}
	var title string
	if err := db.QueryRow("SELECT title FROM songs WHERE id=?", local).Scan(&title); err != nil || title != "手工修正" {
		t.Fatal(title, err)
	}
}
