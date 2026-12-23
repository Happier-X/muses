package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

const davMultiStatusResponse = `<?xml version="1.0" encoding="utf-8"?>
<d:multistatus xmlns:d="DAV:">
  <d:response><d:href>/dav/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop></d:propstat></d:response>
  <d:response><d:href>/dav/Zeta/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop></d:propstat></d:response>
  <d:response><d:href>/dav/alpha%20music/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop></d:propstat></d:response>
  <d:response><d:href>/dav/song.flac</d:href><d:propstat><d:prop><d:getcontentlength>123</d:getcontentlength></d:prop></d:propstat></d:response>
  <d:response><d:href>/dav/alpha%20music/nested/</d:href><d:propstat><d:prop><d:resourcetype><collection/></d:resourcetype></d:prop></d:propstat></d:response>
</d:multistatus>`

func TestWebDavPathHelpers(t *testing.T) {
	if got := normalizeWebDavPath(" music//rock/ "); got != "/music/rock" {
		t.Fatal(got)
	}
	if got := parentWebDavPath("/music/rock"); got == nil || *got != "/music" {
		t.Fatal(got)
	}
	if got := parentWebDavPath("/"); got != nil {
		t.Fatal(got)
	}
	if _, err := checkedWebDavPath("/music/../secret"); err == nil {
		t.Fatal("应拒绝上级目录")
	}
	paths := decodeWebDavSourcePaths(`muses:webdav-paths:v1:["/music","/backup"]`)
	if !reflect.DeepEqual(paths, []string{"/music", "/backup"}) {
		t.Fatal(paths)
	}
}

func TestParseWebDavPropfind(t *testing.T) {
	items := parseWebDavPropfind([]byte(davMultiStatusResponse), "application/xml; charset=utf-8", "http://example.test/dav/")
	if len(items) != 4 {
		t.Fatal(items)
	}
	if items[0].Name != "Zeta" || !items[0].IsDirectory || items[0].URL != "http://example.test/dav/Zeta/" {
		t.Fatal(items[0])
	}
	if items[1].Name != "alpha music" || items[1].URL != "http://example.test/dav/alpha%20music/" {
		t.Fatal(items[1])
	}
}

func TestBrowseWebDavFiltersChildren(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != "PROPFIND" || r.Header.Get("Depth") != "1" {
			t.Fatalf("意外请求 %s Depth=%s", r.Method, r.Header.Get("Depth"))
		}
		user, pass, ok := r.BasicAuth()
		if !ok || user != "user" || pass != "secret" {
			t.Fatal("认证错误")
		}
		if r.URL.Path != "/dav/" {
			t.Fatalf("请求路径错误：%s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		fmt.Fprint(w, davMultiStatusResponse)
	}))
	defer server.Close()
	listing, err := browseWebDav(t.Context(), map[string]any{
		"url": server.URL + "/dav", "username": "user", "password": "secret", "path": "/",
	})
	if err != nil {
		t.Fatal(err)
	}
	if requests != 1 || listing.Path != "/" {
		t.Fatal(requests, listing)
	}
	want := []webDavDirectory{{Name: "alpha music", Path: "/alpha music"}, {Name: "Zeta", Path: "/Zeta"}}
	if !reflect.DeepEqual(listing.Directories, want) {
		t.Fatal(listing.Directories)
	}
}

func TestBrowseWebDavRetriesOnceAfter429(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		fmt.Fprint(w, davMultiStatusResponse)
	}))
	defer server.Close()
	if _, err := browseWebDav(t.Context(), map[string]any{
		"url": server.URL + "/dav", "username": "user", "password": "secret", "path": "/",
	}); err != nil {
		t.Fatal(err)
	}
	if attempts != 2 {
		t.Fatal(attempts)
	}
}

func TestBrowseWebDavAuthFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	_, err := browseWebDav(t.Context(), map[string]any{
		"url": server.URL, "username": "user", "password": "bad", "path": "/",
	})
	if err == nil || err.Error() != "WebDAV 认证失败（HTTP 401）" {
		t.Fatal(err)
	}
}

func TestWebDavEscapedDirectory(t *testing.T) {
	const base = "https://example.test/dav/"
	const encoded = "A+B%20%23%25%3F%252B/"
	items := parseWebDavPropfind([]byte("<response><href>"+encoded+"</href><collection/></response>"), "", base)
	if len(items) != 1 || items[0].Name != "A+B #%?%2B" || items[0].URL != base+encoded {
		t.Fatal(items)
	}
	root, _ := validateWebDavURL(base)
	path, ok := relativeWebDavPath(root, items[0].URL)
	if !ok || path != "/A+B #%?%2B" {
		t.Fatal(path)
	}
}

func TestPrepareWebDavSave(t *testing.T) {
	args := map[string]any{"url": " https://nas.test/dav/ ", "paths": []string{"Music//A+B/", "/Music/A+B", "/第二个目录"}}
	if err := prepareWebDavSave(args); err != nil || args["name"] != "A+B" || args["url"] != "https://nas.test/dav" || !reflect.DeepEqual(args["paths"], []string{"/Music/A+B", "/第二个目录"}) {
		t.Fatal(args, err)
	}
	for _, paths := range [][]string{nil, {"/music/../secret"}, {"/./music"}} {
		args["paths"] = paths
		if err := prepareWebDavSave(args); err == nil {
			t.Fatal(paths)
		}
	}
}
