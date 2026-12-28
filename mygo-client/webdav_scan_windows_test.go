package main

import (
	"context"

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
	saveTestDAVPassword(t)
	prior := http.DefaultTransport
	priorLocal := local
	t.Cleanup(func() { http.DefaultTransport = prior; local = priorLocal })
	local = &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/library/enqueue-untagged" {
			t.Fatal(req.URL)
		}
		requests = append(requests, "入队")
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}
	http.DefaultTransport = roundTrip(func(req *http.Request) (*http.Response, error) {
		user, pw, ok := req.BasicAuth()
		if req.Method != "PROPFIND" || req.URL.Host != "nas.test" || !ok || user != "用户" || pw != "secret" || req.Header.Get("Depth") != "1" {
			t.Fatal("目录请求错误")
		}
		respond := func(entries ...string) (*http.Response, error) {
			body := "<multistatus>"
			for _, href := range entries {
				body += "<response><href>" + href + "</href>"
				if strings.HasSuffix(href, "/") {
					body += "<collection/>"
				}
				body += "</response>"
			}
			return &http.Response{StatusCode: 207, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body + "</multistatus>"))}, nil
		}
		dir := strings.TrimSuffix(strings.TrimPrefix(req.URL.Path, "/dav"), "/")
		requests = append(requests, dir)
		if scanning {
			var progress scanProgress
			if err := readScanProgress(ctx, musicSource{ID: "w", Type: "WEBDAV"}, &progress); err != nil || progress.File != dir {
				t.Fatal(progress, err)
			}
		}
		switch dir {
		case "/music":
			return respond("/dav/music/", "/dav/music/子目录/", "https://foreign.test/dav/music/other/", "/dav/private/", "%2E%2E/private/", "https://nas.test:9999/dav/music/sub/", "封面.jpg", "01%20-%20开场.MP3", "/dav/music/01%20-%20开场.MP3")
		case "/music/子目录":
			if fail {
				return nil, errors.New("目录连接失败")
			}
			return respond("/dav/music/", "A+B%23%25.flac")
		}
		t.Fatal(dir)
		return nil, nil
	})
	if _, err := browseWebDav(ctx, map[string]any{"id": "w", "url": "https://foreign.test/dav", "username": "用户", "path": "/music"}); err == nil || len(requests) > 0 {
		t.Fatal("未拒绝服务器变更")
	}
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
	if err != nil || result.Scanned != 2 || result.Added != 1 || result.Missing != 0 || !slices.Equal(requests, []string{"/music", "/music/子目录"}) {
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
	writePersonal(t, map[string]any{"auto_scrape_enabled": true})
	requests = nil
	if err := enqueueAfterScan(ctx); err != nil || !slices.Equal(requests, []string{"入队"}) {
		t.Fatal(requests, err)
	}
	saveTestDAVPassword(t)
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
