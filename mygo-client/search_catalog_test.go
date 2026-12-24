package main

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

var searchSamples = []string{
	`{"ARTISTPIC":"","HIT":"2249","TOTAL":"2249","PN":"0","RN":"3","abslist":[
        {"ALBUM":"","ALBUMID":"0","ARTIST":"薛之谦&赵英俊","DC_TARGETID":"193507024",
         "DURATION":"22","MUSICRID":"MUSIC_193507024","NAME":"丑八怪",
         "SONGNAME":"丑八怪 (Live)","N_MINFO":"level:ff,bitrate:2000,format:flac,size:23.87Mb","web_albumpic_short":"120/240/abc.jpg","SUBList":[]}]}`,
	`{'TOTAL':'2','abslist':[
            {'MUSICRID':'MUSIC_111','SONGNAME':'歌一','ARTIST':'甲','DURATION':'100'},
            {'MUSICRID':'MUSIC_222','SONGNAME':'歌二','ARTIST':'乙','DURATION':'200','ALBUM':'专辑'}]}`,
	`{"code":0,"req":{"code":0,"data":{"body":{"song":{"totalnum":"100","list":[
        {"id":409068462,"mid":"001TQYtM47BGjK","name":"花海","title":"花海","interval":254,
         "singer":[{"id":4623547,"mid":"002P80KI41I05l","name":"周杰伦"}],
         "album":{"id":0,"mid":"","name":"叶惠美"},"file":{"size_hires":0,"size_flac":18000000}}]}}}}}`,
	`{"result":{"songCount":500,"songs":[
        {"id":509781655,"name":"想你就写信 (Live)","duration":238698,
         "artists":[{"id":6452,"name":"周杰伦"}],
         "album":{"id":36412633,"name":"中国新歌声第二季 第13期","picId":109951163038292176}}]}}`,
	`{"status":1,"error_code":0,"data":{"total":480,"page":1,"pagesize":3,"lists":[
        {"FileHash":"B3A52A7A958BF0AED0EBFBA2E9A818B7","HQFileHash":"1B56126A8A03924F1DD066259C095CBC",
         "SQFileHash":"0A69169202DE95AAF24A9944CCF0730D","SongName":"晴天","SingerName":"周杰伦",
         "AlbumName":"叶惠美","AlbumID":966846,"Duration":269,"HQDuration":269,"SQDuration":269,
         "AlbumImage":"https://imge.kugou.com/stdmusic/240/20200601/abc.jpg"}]}}`,
	`{"status":1,"data":{"total":1,"lists":[
            {"FileHash":"AAA","HQFileHash":"0","SQFileHash":"0","SongName":"歌","SingerName":"甲"}]}}`,
	`{"code":"000000","info":"成功","songResultData":{"totalCount":"401","result":[
        {"id":"1140505222","copyrightId":"60054704965","name":"圣诞星（feat. 杨瑞代）",
         "singers":[{"id":"112","name":"周杰伦"}],
         "albums":[{"id":"1140505221","name":"圣诞星","type":"1"}],
         "newRateFormats":[{"formatType":"HQ","size":"8000000"}],
         "imgItems":[{"imgSizeType":"01","img":"https://d.musicapp.migu.cn/data/oss/cover.jpg"}]}]}}`,
	`{"code":"000000","songResultData":{"totalCount":"1","result":[
            {"id":"999","name":"歌","singers":[{"name":"甲"}]}]}}`,
}

func TestSearchQuality(t *testing.T) {
	for _, tc := range []struct{ want, platform, data string }{
		{"Hi-Res", "tx", `{"file":{"size_hires":100,"size_flac":90}}`},
		{"HQ", "tx", `{"file":{"size_hires":0,"size_flac":0,"size_320mp3":80}}`},
		{"SQ", "kg", `{"SQFileHash":"ABC","SQFileSize":99,"HQFileHash":"DEF"}`},
		{"标准", "kg", `{"SQFileHash":"0000","HQFileHash":"0","FileHash":"ABC"}`},
		{"Hi-Res", "kw", `{"N_MINFO":"level:exhi,bitrate:4000,format:flac,size:60.2M;level:hi,bitrate:320,format:mp3,size:8M"}`},
		{"SQ", "mg", `{"newRateFormats":[{"formatType":"SQ","androidSize":"9900"},{"formatType":"ZQ","size":"0"}]}`},
	} {
		var o catalogObject
		dec := json.NewDecoder(strings.NewReader(tc.data))
		dec.UseNumber()
		if err := dec.Decode(&o); err != nil {
			t.Fatal(err)
		}
		if got := searchQuality(tc.platform, o); got != tc.want {
			t.Error(tc.platform, got, tc.want)
		}
	}
}

func TestCatalogProviders(t *testing.T) {
	for i, c := range []struct {
		platform, id, artist, quality string
		ms                            int64
		more                          bool
	}{
		{"kw", "193507024", "薛之谦&赵英俊", "SQ", 22000, true},
		{"kw", "111", "甲", "", 100000, false},
		{"tx", "001TQYtM47BGjK", "周杰伦", "SQ", 254000, true},
		{"wy", "509781655", "周杰伦", "", 238698, true},
		{"kg", "0A69169202DE95AAF24A9944CCF0730D", "周杰伦", "SQ", 269000, true},
		{"kg", "AAA", "甲", "标准", 0, false},
		{"mg", "60054704965", "周杰伦", "HQ", 0, true},
		{"mg", "999", "甲", "", 0, false},
	} {
		r := providerRequest{Keyword: "歌 & +🎵", Platform: c.platform, Page: 1, PageSize: 30}
		req, err := catalogQueryRequest(t.Context(), r)
		if err != nil || req.Header.Get("Referer") == "" || req.URL.Scheme != "https" {
			t.Fatal(i, err)
		}
		if c.platform == "mg" && req.URL.Query().Get("pageSize") != "20" {
			t.Error(req.URL)
		}
		if c.platform == "kw" && req.URL.Query().Get("all") != r.Keyword {
			t.Error(req.URL)
		}
		page, err := parseSearchPage(r, []byte(searchSamples[i]))
		if err != nil || len(page.Songs) == 0 || *page.HasMore != c.more {
			t.Fatal(i, page, err)
		}
		s := page.Songs[0]
		track := s.displaySong()
		if s.SongID != c.id || s.Artist != c.artist || track.DurationMs != c.ms || track.QualityLabel != c.quality {
			t.Error(i, s)
		}
		var info catalogObject
		if json.Unmarshal([]byte(s.MusicInfoJSON), &info) != nil || info.str("songmid") != c.id {
			t.Error(info)
		}
		switch i {
		case 1:
			if len(page.Songs) != 2 || page.Songs[1].Album != "专辑" {
				t.Error(page)
			}
		case 4:
			if info.str("sqhash") != c.id || info.str("hqhash") == "" || info.str("albumId") != "966846" {
				t.Error(info)
			}
		case 6:
			if info.str("id") != "1140505222" || s.CoverURL == "" {
				t.Error(s)
			}
		}
		if _, err := parseSearchPage(r, []byte("{}")); err == nil {
			t.Fatal("未拒绝异常响应", i)
		}
	}
}

func TestCatalogDetails(t *testing.T) {
	var root catalogObject
	d := json.NewDecoder(strings.NewReader(`{"songs":[{"id":2,"originCoverType":2,"hr":{"size":1},"al":{"picUrl":"https://example.com/new.jpg"}},{"id":1,"originCoverType":1,"sq":{"size":1}},{"id":3,"hMusic":{"bitrate":320000}}]}`))
	d.UseNumber()
	if err := d.Decode(&root); err != nil {
		t.Fatal(err)
	}
	songs := []catalogSong{}
	for _, id := range []string{"1", "2", "3", "4"} {
		s := catalogSong{Platform: "wy", SongID: id, CoverURL: "old"}
		if err := s.encodeInfo(nil); err != nil {
			t.Fatal(err)
		}
		songs = append(songs, s)
	}
	old := songs[3]
	applySearchDetails(songs, root.array("songs"))
	if songs[3] != old || songs[0].CoverURL != "old" || songs[1].CoverURL != "https://example.com/new.jpg" {
		t.Error(songs)
	}
	for i, q := range []string{"SQ", "Hi-Res", "HQ"} {
		s := songs[i].displaySong()
		if s.QualityLabel != q || (s.PerformanceLabel == "原唱") != (i == 0) {
			t.Error(s)
		}
	}
	if got := string(searchJSON([]byte(`{'s':'Don\'t "stop":undefined','v':undefined}`))); got != `{"s":"Don't \"stop\":undefined","v":null}` {
		t.Error(got)
	}
	for _, p := range catalogPlatforms() {
		_, e := searchSong(p.ID, catalogObject{"tags": []any{"原唱"}})
		if e["catalogPerformance"] != "original" {
			t.Error(p.ID)
		}
	}
}

func TestCatalogFallback(t *testing.T) {
	payload, _ := json.Marshal(map[string]any{"platform": "wy", "platforms": []string{"wy", "tx", "kg", "kg", "kw", "other"}, "musicInfoJson": `{"title":"A（歌）","artist":"乙 & 甲","album":"原版","duration":100}`})
	out := catalogCandidates(t.Context(), payload, func(ctx context.Context, r providerRequest) (providerPage, error) {
		if _, ok := ctx.Deadline(); !ok || r.PageSize != 20 || r.Page != 1 || r.Keyword != "A（歌） 乙 & 甲" {
			t.Error(r)
		}
		if r.Platform == "kw" {
			return providerPage{}, context.DeadlineExceeded
		}
		rows := []catalogSong{}
		for i, id := range []string{"1", "2", "3", "4", "5", "6"} {
			ms := int64(110000)
			s := catalogSong{Platform: r.Platform, SongID: r.Platform + id, Name: "a 歌", Artist: "甲/乙", DurationMS: &ms}
			switch i {
			case 0:
				s.Artist = "乙"
			case 1:
				s.Name = "歌"
			case 2:
				ms = 111000
			case 5:
				if r.Platform == "kg" {
					s.Album = "原版"
				}
			}
			rows = append(rows, s)
		}
		return providerPage{Songs: rows}, nil
	})
	var rows []catalogSong
	if err := json.Unmarshal(out, &rows); err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, s := range rows {
		ids = append(ids, s.SongID)
	}
	if !slices.Equal(ids, []string{"kg6", "kg4", "tx4", "tx5"}) {
		t.Fatal(ids)
	}
}

func TestSearchCoverSmoke(t *testing.T) {
	if os.Getenv("MUSES_ONLINE_SMOKE") != "1" {
		t.Skip("仅按需联网")
	}
	for _, p := range []string{"tx", "kg", "wy"} {
		page, err := queryCatalog(t.Context(), providerRequest{Keyword: "周杰伦", Platform: p, Page: 1, PageSize: 10})
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, s := range page.Songs {
			if s.CoverURL != "" {
				n++
			}
		}
		if n == 0 || n*2 < len(page.Songs) {
			t.Error(p, n)
		}
	}
}
