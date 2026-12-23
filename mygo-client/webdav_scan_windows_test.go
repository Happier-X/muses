package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestWebDavSavedBrowseAndScan(t *testing.T) {
	db, _ := testRoomLibrary(t)
	ctx := t.Context()
	if _, err := db.Exec(`UPDATE sources SET url='https://nas.test/dav',username='用户',path='muses:webdav-paths:v1:["/music","/music/子目录"]' WHERE id='w'`); err != nil {
		t.Fatal(err)
	}
	var requests []string
	scanning := false
	fail := false
	local = &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.Method != "POST" {
			t.Fatal(req.Method)
		}
		var args map[string]string
		if err := json.NewDecoder(req.Body).Decode(&args); err != nil {
			t.Fatal(err)
		}
		respond := func(body string) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		}
		if req.URL.Path == "/library/enqueue-untagged" {
			requests = append(requests, "入队")
			return respond("{}")
		}
		if req.URL.Path != "/sources/webdav-list" || args["url"] != "https://nas.test/dav" || args["username"] != "用户" || args["id"] != "w" {
			t.Fatal(req.URL, args)
		}
		if _, ok := args["password"]; ok {
			t.Fatal("不应向目录接口发送密码")
		}
		dir := args["path"]
		requests = append(requests, dir)
		if scanning {
			var progress scanProgress
			if err := readScanProgress(ctx, musicSource{ID: "w", Type: "WEBDAV"}, &progress); err != nil || progress.File != dir {
				t.Fatal(progress, err)
			}
		}
		switch dir {
		case "/music":
			return respond(`{"items":[
 {"href":"/dav/music/","isDirectory":true},
 {"href":"/dav/music/子目录/","isDirectory":true},
 {"href":"https://foreign.test/dav/music/other/","isDirectory":true},
 {"href":"/dav/private/","isDirectory":true},
 {"href":"%2E%2E/private/","isDirectory":true},
 {"href":"https://nas.test:9999/dav/music/sub/","isDirectory":true},
 {"href":"封面.jpg"},
 {"href":"01%20-%20开场.MP3","legacyUrl":"https://nas.test/dav/music/01 - 开场.MP3"},
 {"href":"/dav/music/01%20-%20开场.MP3"}]}`)
		case "/music/子目录":
			if fail {
				return nil, errors.New("目录连接失败")
			}
			return respond(`{"items":[{"href":"/dav/music/","isDirectory":true},{"href":"A+B%23%25.flac"}]}`)
		}
		t.Fatal(dir)
		return nil, nil
	})}
	listing, err := browseWebDav(ctx, map[string]any{"id": "w", "url": "https://nas.test/dav", "username": "用户", "path": "/music"})
	if err != nil || len(listing.Directories) != 1 || listing.Directories[0].Path != "/music/子目录" {
		t.Fatal(listing, err)
	}
	requests = nil
	scanning = true
	oldID := stableSongID("w", "https://nas.test/dav/music/01 - 开场.MP3")
	if _, err := db.Exec(`INSERT INTO songs(id,sourceId,sourceType,path,title,artist,coverUri,lyrics,durationMs,durationSec,tagsVersion,missing)
 VALUES (?,'w','WEBDAV','https://nas.test/dav/music/01 - 开场.MP3','已校正','歌手','file:///cover','歌词',2300,2,1,0)`, oldID); err != nil {
		t.Fatal(err)
	}
	result, err := requestSourceScan(ctx, musicSource{ID: "w", Type: "WEBDAV"})
	if err != nil || result.Scanned != 2 || result.Added != 1 || result.Missing != 0 || !slices.Equal(requests, []string{"/music", "/music/子目录", "入队"}) {
		t.Fatal(result, requests, err)
	}
	if davProgress.Load() != nil {
		t.Fatal("扫描进度未清空")
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM songs WHERE id=? AND path='https://nas.test/dav/music/01 - 开场.MP3' AND title='已校正' AND artist='歌手' AND lyrics='歌词' AND coverUri='file:///cover' AND durationMs=2300 AND missing=0`, oldID).Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM songs WHERE title='A+B#%' AND sourceType='WEBDAV' AND tagsVersion=0 AND durationMs=0 AND coverUri IS NULL AND missing=0`).Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	requests = nil
	again, err := scanWebDavSource(ctx, "w", true)
	if err != nil || again.Added != 0 || len(requests) != 2 {
		t.Fatal(again, requests, err)
	}
	fail = true
	if _, err := scanWebDavSource(ctx, "w", true); err == nil || davProgress.Load() != nil {
		t.Fatal("子目录失败后应停止并清理进度")
	}
	if err := db.QueryRow("SELECT count(*) FROM songs WHERE sourceId='w' AND missing=0").Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}

func TestWebDavReconcileProtection(t *testing.T) {
	db, _ := testRoomLibrary(t)
	ctx := t.Context()
	source, err := loadWebDavSettings(ctx, "w")
	if err != nil {
		t.Fatal(err)
	}
	var files []webDavItem
	for i := 0; i < 10; i++ {
		name := fmt.Sprintf("%d.flac", i)
		files = append(files, webDavItem{Name: name, URL: "https://nas.test/music/" + name})
	}
	if r, err := commitWebDav(ctx, source, files); err != nil || r.Added != 10 {
		t.Fatal(r, err)
	}
	for _, count := range []int{0, 3} {
		if r, err := commitWebDav(ctx, source, files[:count]); err != nil || !r.Skipped {
			t.Fatal(r, err)
		}
	}
	if r, err := commitWebDav(ctx, source, files[:6]); err != nil || r.Skipped || r.Missing != 4 {
		t.Fatal(r, err)
	}
	if r, err := commitWebDav(ctx, source, files); err != nil || r.Added != 0 || r.Missing != 0 {
		t.Fatal(r, err)
	}
	if _, err := db.Exec("UPDATE sources SET path='/changed' WHERE id='w'"); err != nil {
		t.Fatal(err)
	}
	if _, err := commitWebDav(ctx, source, files[:5]); err == nil {
		t.Fatal("扫描期间修改了目录，应拒绝写入")
	}
	var visible int
	if err := db.QueryRow("SELECT count(*) FROM songs WHERE sourceId='w' AND missing=0").Scan(&visible); err != nil || visible != 10 {
		t.Fatal(visible, err)
	}
}

func TestWebDavDiscoveryCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err := discoverWebDav(ctx, webDavSettings{URL: "https://nas.test", Paths: []string{"/"}}, func(context.Context, webDavSettings, string) ([]webDavItem, error) {
		cancel()
		return []webDavItem{{Name: "a.mp3", URL: "https://nas.test/a.mp3"}}, nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
