package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func catalogQueryRequest(ctx context.Context, r providerRequest) (*http.Request, error) {
	if r.Page < 1 || r.PageSize < 1 || r.PageSize > 100 || strings.TrimSpace(r.Keyword) == "" {
		return nil, errors.New("搜索参数无效")
	}
	q := strings.ReplaceAll(url.QueryEscape(r.Keyword), "+", "%20")
	var endpoint, ref string
	switch r.Platform {
	case "kw":
		ref = "https://www.kuwo.cn/"
		endpoint = fmt.Sprintf("https://search.kuwo.cn/r.s?pn=%d&rn=%d&all=%s&ft=music&newsearch=1&alflac=1&itemset=web_2013&client=kt&cluster=0&vermerge=1&rformat=json&encoding=utf8&show_copyright_off=1&pcmp4=1&ver=mbox&plat=pc&vipver=MUSIC_9.1.1.2_BCS2&newver=1&issubtitle=1&pcjson=1", r.Page-1, r.PageSize, q)
	case "tx":
		data, err := json.Marshal(catalogObject{"comm": catalogObject{"ct": "19", "cv": "1859", "uin": "0"}, "req": catalogObject{"method": "DoSearchForQQMusicDesktop", "module": "music.search.SearchCgiService", "param": catalogObject{"num_per_page": r.PageSize, "page_num": r.Page, "query": r.Keyword, "search_type": 0}}})
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://u.y.qq.com/cgi-bin/musicu.fcg", bytes.NewReader(data))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Referer", "https://y.qq.com/")
		}
		return req, err
	case "kg":
		ref = "https://www.kugou.com/"
		endpoint = fmt.Sprintf("https://songsearch.kugou.com/song_search_v2?keyword=%s&page=%d&pagesize=%d&platform=WebFilter&format=json", q, r.Page, r.PageSize)
	case "wy":
		ref = "https://music.163.com/"
		endpoint = fmt.Sprintf("https://music.163.com/api/search/get?s=%s&type=1&offset=%d&limit=%d&total=true", q, (r.Page-1)*r.PageSize, r.PageSize)
	case "mg":
		ref = "https://m.music.migu.cn/"
		endpoint = fmt.Sprintf("https://pd.musicapp.migu.cn/MIGUM2.0/v1.0/content/search_all.do?ua=Android_migu&version=5.0.1&text=%s&pageNo=%d&pageSize=20&searchSwitch=", q, r.Page) + url.QueryEscape("{\"song\":1,\"album\":0,\"singer\":0,\"tagSong\":0,\"mvSong\":0,\"songlist\":0,\"bestShow\":1}")
	default:
		return nil, errors.New("不支持的搜索平台")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err == nil {
		req.Header.Set("Referer", ref)
	}
	return req, err
}

func queryCatalog(ctx context.Context, r providerRequest) (providerPage, error) {
	req, err := catalogQueryRequest(ctx, r)
	if err != nil {
		return providerPage{}, err
	}
	data, err := catalogResponse(req, 8<<20)
	if err != nil {
		return providerPage{}, err
	}
	page, err := parseSearchPage(r, data)
	if err == nil && r.Platform == "wy" {
		fillSearchDetails(ctx, page.Songs)
	}
	return page, err
}

// 酷我旧接口可能使用单引号和未定义值。只替换字符串外的标记。
func searchJSON(data []byte) []byte {
	if json.Valid(data) {
		return data
	}
	out := make([]byte, 0, len(data))
	var quote byte
	for i := 0; i < len(data); i++ {
		b := data[i]
		if quote == 0 {
			switch {
			case b == '\'' || b == '"':
				quote = b
				b = '"'
			case b == 'u' && bytes.HasPrefix(data[i:], []byte("undefined")):
				out = append(out, "null"...)
				i += 8
				continue
			}
		} else if b == '\\' && i+1 < len(data) {
			i++
			if data[i] != '\'' {
				out = append(out, '\\')
			}
			b = data[i]
		} else if b == quote {
			quote = 0
			b = '"'
		} else if b == '"' {
			out = append(out, '\\')
		}
		out = append(out, b)
	}
	return out
}

func parseSearchPage(r providerRequest, data []byte) (providerPage, error) {
	if r.Platform == "kw" {
		data = searchJSON(data)
	}
	var root catalogObject
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil {
		return providerPage{}, err
	}
	var group catalogObject
	var key, total string
	switch r.Platform {
	case "kw":
		group, key, total = root, "abslist", "TOTAL"
		if _, ok := group[key].([]any); !ok {
			group = nil
		}
	case "kg":
		group, key, total = root.obj("data"), "lists", "total"
	case "tx":
		group, key, total = root.obj("req").obj("data").obj("body").obj("song"), "list", "totalnum"
	case "wy":
		group, key, total = root.obj("result"), "songs", "songCount"
	case "mg":
		group, key, total = root.obj("songResultData"), "result", "totalCount"
		r.PageSize = 20
	}
	if group == nil {
		return providerPage{}, errors.New("搜索响应缺少歌曲列表")
	}
	rows := group.array(key)
	songs := make([]catalogSong, 0, len(rows))
	for _, row := range rows {
		song, extra := searchSong(r.Platform, row)
		if song.SongID == "" || song.Name == "" {
			continue
		}
		if err := song.encodeInfo(extra); err != nil {
			return providerPage{}, err
		}
		songs = append(songs, song)
	}
	more := len(songs) >= r.PageSize
	if n := group.number(total); n > 0 {
		end := r.Page * r.PageSize
		if r.Platform == "kw" || r.Platform == "wy" {
			end = (r.Page-1)*r.PageSize + len(songs)
		}
		more = int64(end) < n
	}
	return providerPage{Songs: songs, HasMore: &more}, nil
}

func searchSong(platform string, o catalogObject) (catalogSong, map[string]string) {
	s := catalogSong{Platform: platform}
	e := map[string]string{"catalogQuality": searchQuality(platform, o)}
	tags, _ := o["tags"].([]any)
	for _, tag := range tags {
		if tag == "原唱" {
			e["catalogPerformance"] = "original"
		}
	}
	nonzero := func(k string) string {
		if v := o.str(k); v != "0" {
			return v
		}
		return ""
	}
	first := func(key, field string) string {
		for _, v := range o.array(key) {
			if x := v.str(field); x != "" {
				return x
			}
		}
		return ""
	}
	switch platform {
	case "kw":
		id := o.str("MUSICRID")
		s.SongID = id[strings.LastIndex(id, "_")+1:]
		if s.SongID == "" {
			s.SongID = o.str("DC_TARGETID")
		}
		s.Name, s.Artist, s.Album, s.DurationMS = o.str("SONGNAME"), o.str("ARTIST"), o.str("ALBUM"), o.num("DURATION")
		s.CoverURL = o.str("web_albumpic_short")
		if s.CoverURL != "" && !strings.HasPrefix(s.CoverURL, "http") {
			s.CoverURL = "https://img1.kuwo.cn/star/albumcover/" + s.CoverURL
		}
	case "tx":
		a := o.obj("album")
		s.SongID, s.Name, s.Artist, s.Album, s.DurationMS = o.str("mid"), o.first("name", "title"), o.names("singer", "name"), a.str("name"), o.num("interval")
		if id, _, _ := strings.Cut(a.first("mid", "pmid"), "_"); id != "" {
			s.CoverURL = "https://y.gtimg.cn/music/photo_new/T002R300x300M000" + id + ".jpg"
		}
	case "kg":
		sq, hq, album := nonzero("SQFileHash"), nonzero("HQFileHash"), nonzero("AlbumID")
		e["sqhash"], e["SQFileHash"], e["hqhash"], e["HQFileHash"], e["albumId"], e["album_id"] = sq, sq, hq, hq, album, album
		s.SongID = sq
		if s.SongID == "" {
			s.SongID = hq
		}
		if s.SongID == "" {
			s.SongID = nonzero("FileHash")
		}
		s.Name, s.Artist, s.Album, s.DurationMS = o.str("SongName"), o.str("SingerName"), o.str("AlbumName"), o.num("SQDuration", "HQDuration", "Duration")
		s.CoverURL = strings.ReplaceAll(o.first("AlbumImage", "Image"), "{size}", "240")
	case "wy":
		s.SongID, s.Name, s.Artist, s.Album, s.DurationMS = o.str("id"), o.str("name"), o.names("artists", "name"), o.obj("album").str("name"), o.num("duration")
		s.CoverURL = o.obj("album").str("picUrl")
	case "mg":
		s.SongID = nonzero("copyrightId")
		if s.SongID == "" {
			s.SongID = o.str("id")
		}
		e["id"] = o.str("id")
		s.Name, s.Artist, s.Album, s.CoverURL = o.str("name"), o.names("singers", "name"), first("albums", "name"), first("imgItems", "img")
	}
	if platform != "wy" && s.DurationMS != nil {
		*s.DurationMS *= 1000
	}
	if !strings.HasPrefix(s.CoverURL, "http") {
		s.CoverURL = ""
	}
	return s, e
}

var kwRate = regexp.MustCompile("bitrate:([0-9]+),format:\\w+,size:([0-9.]+)")

func searchQuality(p string, o catalogObject) string {
	labels := []string{"Hi-Res", "SQ", "HQ", "标准"}
	best := len(labels)
	switch p {
	case "wy":
		return wyQuality(o)
	case "tx":
		for i, k := range []string{"size_hires", "size_flac", "size_320mp3", "size_128mp3"} {
			if o.obj("file").number(k) > 0 {
				return labels[i]
			}
		}
	case "kg":
		for i, k := range []string{"Res", "SQ", "HQ", ""} {
			size := o.num(k + "FileSize")
			if strings.Trim(o.str(k+"FileHash"), "0") != "" && (size == nil || *size > 0) {
				return labels[i]
			}
		}
	case "kw":
		for _, m := range kwRate.FindAllStringSubmatch(o.str("N_MINFO"), -1) {
			if size, _ := strconv.ParseFloat(m[2], 64); size > 0 {
				if i, ok := map[string]int{"4000": 0, "2000": 1, "320": 2, "192": 3, "128": 3}[m[1]]; ok {
					best = min(best, i)
				}
			}
		}
	case "mg":
		for _, k := range []string{"newRateFormats", "rateFormats", "audioFormats"} {
			for _, f := range o.array(k) {
				if max(f.number("size"), f.number("androidSize"), f.number("asize"), f.number("isize")) > 0 {
					if i, ok := map[string]int{"ZQ": 0, "SQ": 1, "HQ": 2, "PQ": 3, "LQ": 3}[f.str("formatType")]; ok {
						best = min(best, i)
					}
				}
			}
		}
	}
	if best < len(labels) {
		return labels[best]
	}
	return "unknown"
}

func fillSearchDetails(ctx context.Context, songs []catalogSong) {
	ids := []string{}
	seen := map[string]bool{}
	for _, s := range songs {
		if _, err := strconv.ParseUint(s.SongID, 10, 64); err == nil && !seen[s.SongID] {
			seen[s.SongID] = true
			ids = append(ids, s.SongID)
		}
	}
	if len(ids) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://music.163.com/api/song/detail/?ids=%5B"+strings.Join(ids, ",")+"%5D", nil)
	if err != nil {
		return
	}
	req.Header.Set("Referer", "https://music.163.com/")
	data, err := catalogResponse(req, 8<<20)
	if err != nil {
		return
	}
	var root catalogObject
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if d.Decode(&root) != nil {
		return
	}
	applySearchDetails(songs, root.array("songs"))
}

func applySearchDetails(songs []catalogSong, details []catalogObject) {
	byID := map[string]catalogObject{}
	for _, o := range details {
		byID[o.str("id")] = o
	}
	for i, s := range songs {
		o := byID[s.SongID]
		if o == nil {
			continue
		}
		var info catalogObject
		if json.Unmarshal([]byte(s.MusicInfoJSON), &info) != nil || info == nil {
			continue
		}
		info["originCoverType"] = o.number("originCoverType")
		info["catalogQuality"] = wyQuality(o)
		if b, err := json.Marshal(info); err == nil {
			songs[i].MusicInfoJSON = string(b)
		}
		if cover := o.obj("album", "al").str("picUrl"); cover != "" {
			songs[i].CoverURL = cover
		}
	}
}
