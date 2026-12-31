package main

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCatalogPages(t *testing.T) {
	var c catalogSession
	row := catalogSong{Platform: "wy", SongID: "1", Name: "歌曲🎵", MusicInfoJSON: "{\"name\":\"歌曲🎵\"}"}
	add := func(group, parent string, rows ...catalogSong) string {
		t.Helper()
		id, err := c.register(group, parent, "flac", rows)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := add("wy", "", row)
	row.Name = "另一个版本"
	other := row
	other.SongID = "2"
	next := add("wy", first, row, other)
	if _, err := c.register("tx", first, "", nil); err == nil {
		t.Fatal("接受了跨平台翻页")
	}
	if _, err := c.register("tx", "", "", []catalogSong{row}); err == nil {
		t.Fatal("接受了跨平台数据")
	}
	rows := c.selectTracks([]string{next, first}, nil)
	if len(rows) != 2 || rows[0].Title != "歌曲🎵" || len(c.selectTracks([]string{first}, nil)) != 1 {
		t.Fatal(rows)
	}
	if rows[0].Path != "muslx://wy/"+base64.RawURLEncoding.EncodeToString([]byte(row.MusicInfoJSON))+"?src=online&q=flac" {
		t.Fatal(rows[0])
	}
	add("preview", "", row)
	rows = c.selectTracks(nil, []string{"online:wy:2", "online:wy:1", "online:wy:1"})
	if len(rows) != 2 || rows[0].ID != "online:wy:2" || rows[1].Title != row.Name {
		t.Fatal(rows)
	}
	for range 11 {
		add("wy", "", row)
	}
	if len(c.pages) != 13 || len(c.selectTracks([]string{first}, nil)) != 0 || len(c.selectTracks([]string{next}, nil)) != 2 {
		t.Fatal("淘汰顺序错误")
	}
}

func TestCatalogPageBranches(t *testing.T) {
	var c catalogSession
	add := func(parent, id string) string {
		t.Helper()
		page, err := c.register("wy", parent, "flac", []catalogSong{{Platform: "wy", SongID: id, Name: id, MusicInfoJSON: "{}"}})
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	parent := add(add(add("", "1"), "2"), "3")
	left, right := add(parent, "4"), add(parent, "5")
	tracks := c.selectTracks([]string{left}, nil)
	if len(tracks) != 4 || tracks[3].Title != "4" {
		t.Fatal(tracks)
	}
	tracks[0].Title = "修改副本"
	for range 10 {
		add("", "6")
	}
	tracks = c.selectTracks([]string{left, right}, nil)
	if len(tracks) != 5 || tracks[0].Title != "1" || tracks[3].Title != "4" || tracks[4].Title != "5" {
		t.Fatal(tracks)
	}
}

func flacHeader(seconds uint64) []byte {
	h := make([]byte, 42)
	copy(h, "fLaC\x00\x00\x00\x22")
	binary.BigEndian.PutUint64(h[18:], 44100<<44|seconds*44100)
	return h
}

func TestCatalogMedia(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/image") {
			w.Header().Set("Content-Type", "image/png")
			if r.URL.Path == "/image-large" {
				w.Write(make([]byte, 2<<20+1))
			} else {
				w.Write([]byte("png"))
			}
			return
		}
		if r.URL.Path == "/not-image" {
			w.Header().Set("Content-Type", "audio/flac")
			w.Write(flacHeader(235))
			return
		}
		if r.Header.Get("User-Agent") != "LX-Music-Mobile" {
			t.Error(r.Header)
		}
		expected := "bytes=0-65535"
		if r.URL.Path == "/short" {
			expected = "bytes=0-0"
		}
		if r.Header.Get("Range") != expected {
			t.Error(r.Header)
		}
		w.Header().Set("Content-Type", "audio/flac")
		switch r.URL.Path {
		case "/short":
			w.Write([]byte{1})
		case "/picture":
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte("png"))
		case "/deny":
			w.WriteHeader(403)
		case "/text":
			w.Header().Set("Content-Type", "text/html")
		case "/json":
			w.Header().Set("Content-Type", "application/json")
		case "/sample":
			w.Write(flacHeader(60))
		case "/full":
			w.Write(flacHeader(235))
		case "/unknown":
			w.Write(make([]byte, 64))
		}
	}))
	defer server.Close()
	for _, tc := range []struct {
		op, path string
		duration int64
		want     string
	}{
		{"image", "/image", 0, "png"}, {"image", "/image-large", 0, ""}, {"image", "/not-image", 0, ""},
		{"probe", "/empty", 240000, ""}, {"probe", "/picture", 240000, ""}, {"probe", "/deny", 240000, ""}, {"probe", "/text", 240000, ""}, {"probe", "/json", 240000, ""},
		{"probe", "/short", 60000, "\x01"}, {"probe", "/sample", 240000, ""}, {"probe", "/full", 240000, "\x01"}, {"probe", "/unknown", 240000, "\x01"},
	} {
		b, _ := json.Marshal(catalogCommand{Op: tc.op, URL: server.URL + tc.path, ExpectedMS: tc.duration})
		var got []byte
		if tc.op == "image" {
			got = catalogMedia(t.Context(), server.URL+tc.path, true, 0)
		} else {
			got = catalogDispatch(t.Context(), b, nil)
		}
		if string(got) != tc.want {
			t.Errorf("%s 响应长度 %d", tc.path, len(got))
		}
	}
}

func TestCatalogHeader(t *testing.T) {
	mp3 := make([]byte, 64)
	copy(mp3, []byte{0xff, 0xfb, 0x90})
	copy(mp3[36:], "Xing")
	mp3[43] = 1
	binary.BigEndian.PutUint32(mp3[44:], 2297)
	if d := audioHeaderDuration(mp3); d < 59000 || d > 61000 {
		t.Fatal(d)
	}
	copy(mp3[36:], "VBRI")
	binary.BigEndian.PutUint32(mp3[50:], 2297)
	if d := audioHeaderDuration(mp3); d < 59000 || d > 61000 {
		t.Fatal(d)
	}
	mp4 := make([]byte, 44)
	copy(mp4, "\x00\x00\x00\x08ftyp\x00\x00\x00\x24moov\x00\x00\x00\x1cmvhd")
	mp4[39], mp4[43] = 1, 60
	if d := audioHeaderDuration(mp4); d != 60000 {
		t.Fatal(d)
	}
	for _, data := range [][]byte{mp4[:30], mp3[:30], nil, make([]byte, 128), flacHeader(0), []byte("ID3\x00\x00\x00\xff\x00\x00\x00")} {
		if d := audioHeaderDuration(data); d != 0 {
			t.Fatal(d)
		}
	}
}

func TestSearchPlaybackQueueKeepsPageReference(t *testing.T) {
	row := catalogSong{Platform: "wy", SongID: "134157", Name: "首版", MusicInfoJSON: "{}"}
	page, err := currentCatalog.register("wy", "", "flac", []catalogSong{row})
	if err != nil {
		t.Fatal(err)
	}
	row.Name = "新版"
	if _, err = currentCatalog.register("wy", "", "128k", []catalogSong{row}); err != nil {
		t.Fatal(err)
	}
	args := map[string]string{"scope": "search", "pageId": page, "songId": "online:wy:134157"}
	q, err := resolvePlaybackQueue(t.Context(), args)
	if err != nil || len(q.Queue) != 1 || q.Queue[0] != args["songId"] || len(q.Online) != 1 || q.Online[0].Title != "首版" || !strings.Contains(q.Online[0].Path, "q=flac") {
		t.Fatal(q, err)
	}
	args["songId"] = "online:wy:other"
	if _, err = resolvePlaybackQueue(t.Context(), args); err == nil {
		t.Fatal("允许播放页面以外的歌曲")
	}
	args["pageId"] = "expired"
	if _, err = resolvePlaybackQueue(t.Context(), args); err == nil {
		t.Fatal("允许播放过期页面")
	}
}
