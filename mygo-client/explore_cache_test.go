package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWYLists(t *testing.T) {
	raw := []byte(`{"code":200,"result":[{"id":9007199254740993,"name":"甲","picUrl":"http://p1.music.126.net/a","trackCount":8},{"id":"9007199254740993","name":"乙","picUrl":"x"},{"name":"无编号"},{"id":2,"name":"无封面"}]}`)
	rows, err := wyCatalog(raw, "result")
	if err != nil || len(rows) != 1 || rows[0].ID != "9007199254740993" || rows[0].Title != "甲" || *rows[0].TrackCount != 8 || rows[0].CoverURL != "https://p1.music.126.net/a" {
		t.Fatal(rows, err)
	}
	for _, bad := range []string{`{"code":403,"result":[]}`, `{"code":200}`, `{"code":200,"result":[]}`, `{"code":200,"result":["坏数据"]}`} {
		if _, err := wyCatalog([]byte(bad), "result"); err == nil {
			t.Fatal(bad)
		}
	}
	rows, err = wyCatalog([]byte(`{"code":200,"playlists":[{"id":"7","name":"精选","coverImgUrl":"http://a","creator":{"nickname":"小明"}}]}`), "playlists")
	if err != nil || len(rows) != 1 || rows[0].Creator != "小明" || rows[0].CoverURL != "https://a" {
		t.Fatal(rows, err)
	}
	if catalogCoverID("https://p1.music.126.net.invalid/a") != "" || catalogCoverID("http://p1.music.126.net/a") == "" {
		t.Fatal("封面地址判断异常")
	}
}
func TestWYTracks(t *testing.T) {
	songs, err := wyTracks([]byte(`{"code":200,"result":{"tracks":[{"id":7,"name":"甲","dt":1501,"al":{"id":32,"name":"专辑"},"ar":[{"name":"甲"},{"name":"乙"}],"h":{"br":320000}},{"id":7,"name":"重复"},{"id":"8","name":"乙","duration":2000,"artists":[{"name":"歌手"}],"sqMusic":{"size":1}},{"id":9,"name":"丙"}]}}`))
	if err != nil || len(songs) != 3 || songs[0].Artist != "甲/乙" || songs[1].Artist != "歌手" || *songs[0].DurationMS != 1501 || songs[2].DurationMS != nil {
		t.Fatal(songs, err)
	}
	for i, label := range []string{"HQ", "SQ", "unknown"} {
		var info map[string]any
		if json.Unmarshal([]byte(songs[i].MusicInfoJSON), &info) != nil || info["catalogQuality"] != label || info["songmid"] != songs[i].SongID || i == 0 && (info["interval"] != float64(1) || info["albumId"] != "32") {
			t.Fatal(info)
		}
	}
}
func TestChartPlatforms(t *testing.T) {
	for _, c := range []struct {
		p                         chartProvider
		catalog, song, cover, key string
	}{
		{qqCharts, `{"group":[{"toplist":[{"topId":1,"title":"甲","cover":{"url":"图"}}]}]}`, `{"mid":"A","title":"曲","interval":3,"album":{"mid":"B"},"singer":[{"name":"乙"}]}`, "图", `"albumMid":"B"`},
		{kgCharts, `{"info":[{"rankid":1,"rankname":"甲","banner_9":"图{size}"}]}`, `{"hash":"A","songname":"曲","duration":3,"audio_id":76,"authors":[{"author_name":"乙"}]}`, "图240", `"audioId":"76"`},
	} {
		var root, row catalogObject
		catalog := json.NewDecoder(strings.NewReader(c.catalog))
		songDecoder := json.NewDecoder(strings.NewReader(c.song))
		catalog.UseNumber()
		songDecoder.UseNumber()
		if catalog.Decode(&root) != nil || songDecoder.Decode(&row) != nil {
			t.Fatal("样本格式异常")
		}
		items, err := c.p.items(root)
		if err != nil || len(items) != 1 || items[0].CoverURL != c.cover {
			t.Fatal(items, err)
		}
		song, err := c.p.song(row)
		if err != nil || song.SongID != "A" || song.Artist != "乙" || *song.DurationMS != 3000 || !strings.Contains(song.MusicInfoJSON, c.key) {
			t.Fatal(song, err)
		}
	}
}
func TestChartPagination(t *testing.T) {
	for _, n := range []int{20, 365} {
		songs, err := collectChartPages(func(page int) ([]catalogSong, bool, error) {
			var result []catalogSong
			for i := (page - 1) * 100; i < min(page*100, n); i++ {
				result = append(result, catalogSong{SongID: strconv.Itoa(i)})
			}
			return result, page*100 < n, nil
		})
		if err != nil || len(songs) != n {
			t.Fatal(err, len(songs))
		}
		for i, v := range songs {
			if v.SongID != strconv.Itoa(i) {
				t.Fatal(i)
			}
		}
	}
	for _, fail := range []bool{true, false} {
		songs, err := collectChartPages(func(page int) ([]catalogSong, bool, error) {
			if page > 2 {
				t.Fatal("分页未停止")
			}
			if page == 2 && fail {
				return nil, false, errors.New("失败")
			}
			return []catalogSong{{SongID: "1"}}, true, nil
		})
		if err == nil || songs != nil {
			t.Fatal("不应返回残缺的榜单")
		}
	}
}
func TestExploreLegacyAndRefresh(t *testing.T) {
	c := exploreCache{t.TempDir(), filepath.Join(t.TempDir(), "旧设置")}
	field := func(tag byte, s string) string { return string(binary.AppendUvarint([]byte{tag}, uint64(len(s)))) + s }
	entry := func(k, v string) string { return field(10, field(10, k)+field(18, field(42, v))) }
	raw := entry("online_chart_catalog_cache", `{"wy":[{"chartId":"7","name":"周榜","updateInfo":"每周"}]}`) + entry("online_chart_songs_cache", `{"wy:7":{"songs":[{"songId":"8","name":"甲"}]}}`) + entry("featured_playlists_v1", fmt.Sprintf(`{"updatedAt":%d,"recommended":true,"items":[{"id":"1","title":"旧"}]}`, time.Now().UnixMilli()))
	if err := os.WriteFile(c.legacy, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	if c.trackTTL("7") != 7*24*time.Hour || len(c.oldSongs("7").Items) != 1 {
		t.Fatal("旧榜单读取失败")
	}
	calls := 0
	fetch := func() ([]catalogItem, error) { calls++; return nil, errors.New("离线") }
	load := func(ctx context.Context, force bool) ([]catalogItem, string, error) {
		return cachedExplore(ctx, c, "playlists", force, time.Hour, c.oldPlaylists, fetch, "回退")
	}
	if rows, msg, err := load(t.Context(), false); len(rows) != 1 || rows[0].Title != "旧" || msg != "" || err != nil || calls != 0 {
		t.Fatal(rows, msg, err, calls)
	}
	if err := os.Remove(c.legacy); err != nil {
		t.Fatal(err)
	}
	if rows, msg, err := load(t.Context(), true); len(rows) != 1 || msg != "回退" || err != nil || calls != 1 {
		t.Fatal(rows, msg, err, calls)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := load(ctx, true); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for i := 1; i <= 23; i++ {
		c.save("tracks-"+strconv.Itoa(i), i)
	}
	entries, _ := os.ReadDir(c.dir)
	if len(entries) != 21 {
		t.Fatal(len(entries))
	}
}

func TestLiveChartCatalogs(t *testing.T) {
	if os.Getenv("MUSES_ONLINE_SMOKE") != "1" {
		t.Skip("按需联网")
	}
	t.Run("推荐歌单", func(t *testing.T) {
		rows, err := getWYCatalog(t.Context(), "personalized/playlist?limit=12", "result")
		if err != nil || len(rows) == 0 {
			t.Fatal(err)
		}
		id := catalogCoverID(rows[0].CoverURL)
		if id == "" {
			t.Fatal(rows[0].CoverURL)
		}
		if data, err := loadCover(t.Context(), id); err != nil || len(data) == 0 {
			t.Fatal(err)
		}
	})
	for _, p := range []chartProvider{qqCharts, kgCharts, "wy"} {
		t.Run(string(p), func(t *testing.T) {
			ctx := t.Context()
			var rows []catalogItem
			var songs []catalogSong
			var err error
			if p == "wy" {
				rows, err = getWYCatalog(ctx, "toplist", "list")
			} else {
				rows, err = p.catalog(ctx)
			}
			if err != nil || len(rows) == 0 {
				t.Fatal(err)
			}
			if p == "wy" {
				b, e := catalogRequest(ctx, wyAPI+"playlist/detail?id="+rows[0].ID, 32<<20)
				if e != nil {
					t.Fatal(e)
				}
				songs, err = wyTracks(b)
			} else {
				songs, err = p.tracks(ctx, rows[0].ID)
			}
			if err != nil || len(songs) == 0 || songs[0].SongID == "" || !json.Valid([]byte(songs[0].MusicInfoJSON)) {
				t.Fatal(err)
			}
		})
	}
}
