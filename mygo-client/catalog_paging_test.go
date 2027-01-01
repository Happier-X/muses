package main

import (
	"strconv"
	"strings"
	"testing"
)

func TestCatalogPageReferences(t *testing.T) {
	var c catalogSession
	duration := int64(215000)
	first := catalogSong{Platform: "wy", SongID: "1", Name: "首版", Artist: "歌手", Album: "专辑", DurationMS: &duration,
		CoverURL: "https://example.test/cover", MusicInfoJSON: `{"catalogQuality":"SQ","originCoverType":1}`}
	later := first
	later.Name = "更新版"
	second := catalogSong{Platform: "wy", SongID: "2", Name: "无时长", MusicInfoJSON: "{}"}
	register := func(parent string, songs ...catalogSong) string {
		t.Helper()
		page, err := c.register("wy", parent, "flac", songs)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	page := register("", first, later)
	page = register(page, later, second, second)
	page = register(page, later, second)
	register("", later)
	tracks := c.selectTracks([]string{page}, nil)
	if len(tracks) != 2 || tracks[0].ID != first.displaySong().ID || tracks[0].Title != first.Name ||
		tracks[0].Artist != first.Artist || tracks[0].Album != first.Album || tracks[0].CoverURI != first.CoverURL ||
		tracks[0].DurationMS != duration || tracks[1].DurationMS != 0 || tracks[1].ID != second.displaySong().ID {
		t.Fatal("翻页必须保留首次登记的引用与展示数据", tracks)
	}
	byID := c.selectTracks(nil, []string{tracks[1].ID, "缺失", tracks[0].ID, tracks[1].ID})
	if len(byID) != 2 || byID[0] != tracks[1] || byID[1].Title != later.Name {
		t.Fatal("按编号查询应遵循请求顺序并选取最近页面的版本", byID)
	}
	byID[0].Title = "修改副本"
	if got := c.selectTracks(nil, []string{tracks[1].ID}); len(got) != 1 || got[0].Title != second.Name {
		t.Fatal("修改结果影响了已登记的曲目", got)
	}
}

func BenchmarkCatalogPagination(b *testing.B) {
	pages := make([][]catalogSong, 12)
	for i := range pages {
		for j := range 30 {
			id := strconv.Itoa(i*29 + j)
			pages[i] = append(pages[i], catalogSong{Platform: "wy", SongID: id, Name: "歌曲" + id,
				MusicInfoJSON: `{"id":"` + id + `","catalogQuality":"SQ","metadata":"` + strings.Repeat("测", 80) + `"}`})
		}
	}
	build := func(c *catalogSession) {
		var parent string
		for _, songs := range pages {
			id, err := c.register("wy", parent, "flac", songs)
			if err != nil {
				b.Fatal(err)
			}
			parent = id
		}
	}
	b.Run("翻页", func(b *testing.B) {
		for b.Loop() {
			var c catalogSession
			build(&c)
		}
	})
	var c catalogSession
	build(&c)
	b.Run("混合查询", func(b *testing.B) {
		ids := []string{"online:wy:0", "online:wy:348", "已失效"}
		for b.Loop() {
			if tracks := c.selectTracks(nil, ids); len(tracks) != 2 || tracks[1].ID != ids[1] {
				b.Fatal("跨页查询结果不完整")
			}
		}
	})
}
