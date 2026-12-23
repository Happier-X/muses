package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

func (o catalogObject) array(key string) []catalogObject {
	list, _ := o[key].([]any)
	var rows []catalogObject
	for _, v := range list {
		if row, ok := v.(map[string]any); ok {
			rows = append(rows, row)
		}
	}
	return rows
}
func (o catalogObject) first(keys ...string) string {
	for _, k := range keys {
		if s := o.str(k); strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
func (o catalogObject) names(key, field string) string {
	var names []string
	for _, item := range o.array(key) {
		if s := item.first(field); s != "" {
			names = append(names, s)
		}
	}
	return strings.Join(names, "/")
}

type chartProvider string

const (
	qqCharts      chartProvider = "tx"
	kgCharts      chartProvider = "kg"
	chartPageSize               = 100
)

func (p chartProvider) request(ctx context.Context, id int64, page int) (catalogObject, error) {
	var req *http.Request
	var err error
	switch p {
	case qqCharts:
		method, param := "GetAll", map[string]any{}
		if id != 0 {
			method = "GetDetail"
			param = map[string]any{"topId": id, "offset": (page - 1) * chartPageSize, "num": chartPageSize}
		}
		body, err := json.Marshal(map[string]any{"comm": map[string]int{"ct": 24, "cv": 0}, "req": map[string]any{"module": "musicToplist.ToplistInfoServer", "method": method, "param": param}})
		if err != nil {
			return nil, err
		}
		req, err = http.NewRequestWithContext(ctx, "POST", "https://u.y.qq.com/cgi-bin/musicu.fcg", bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Referer", "https://y.qq.com/")
		req.Header.Set("Content-Type", "application/json")
	case kgCharts:
		path := "list?version=9108&plat=0&showtype=2&parentid=0&apiver=2&pagesize=100"
		if id != 0 {
			path = fmt.Sprintf("song?version=9108&plat=0&pagesize=%d&page=%d&rankid=%d", chartPageSize, page, id)
		}
		req, err = http.NewRequestWithContext(ctx, "GET", "https://mobiles.kugou.com/api/v3/rank/"+path, nil)
		if err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("无效的榜单平台")
	}
	data, err := catalogResponse(req, 8<<20)
	if err != nil {
		return nil, err
	}
	var root catalogObject
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err = dec.Decode(&root); err != nil {
		return nil, err
	}
	if p == qqCharts {
		root = root.obj("req")
	}
	result := root.obj("data")
	if result == nil {
		return nil, errors.New("榜单结构异常")
	}
	return result, nil
}

func (p chartProvider) catalog(ctx context.Context) ([]catalogItem, error) {
	root, err := p.request(ctx, 0, 1)
	if err != nil {
		return nil, err
	}
	return p.items(root)
}
func (p chartProvider) items(root catalogObject) ([]catalogItem, error) {
	rows := root.array("info")
	if p == qqCharts {
		rows = nil
		for _, group := range root.array("group") {
			rows = append(rows, group.array("toplist")...)
		}
	}
	var result []catalogItem
	seen := map[string]bool{}
	for _, row := range rows {
		item := catalogItem{ID: row.str("rankid"), Title: row.str("rankname"), CoverURL: strings.ReplaceAll(row.str("banner_9"), "{size}", "240"), UpdateInfo: row.str("update_frequency")}
		if p == qqCharts {
			item = catalogItem{ID: row.str("topId"), Title: row.str("title"), UpdateInfo: row.first("period", "titleDetail"), CoverURL: row.obj("cover").first("defaultUrl", "url", "smallUrl")}
			if item.CoverURL == "" {
				item.CoverURL = row.str("cover")
			}
		}
		id, _ := strconv.ParseInt(item.ID, 10, 64)
		if id > 0 && item.Title != "" && !seen[item.ID] {
			result = append(result, item)
			seen[item.ID] = true
		}
	}
	if len(result) == 0 {
		return nil, errors.New("榜单目录为空")
	}
	return result, nil
}

func (p chartProvider) song(row catalogObject) (catalogSong, error) {
	s := catalogSong{Platform: string(p)}
	var sec *int64
	var extra map[string]string
	if p == qqCharts {
		album := row.obj("album")
		s.SongID, s.Name, s.Artist, s.Album = row.str("mid"), row.first("name", "title"), row.names("singer", "name"), album.str("name")
		sec = row.num("interval")
		mid := album.str("mid")
		if mid == "" {
			mid, _, _ = strings.Cut(album.str("pmid"), "_")
		}
		if mid != "" {
			s.CoverURL = "https://y.gtimg.cn/music/photo_new/T002R300x300M000" + mid + ".jpg"
		}
		extra = map[string]string{"albumMid": album.str("mid")}
	} else {
		s.SongID, s.Name, s.Artist = row.str("hash"), row.str("songname"), row.names("authors", "author_name")
		if s.Artist == "" {
			s.Artist = row.str("singername")
		}
		sec = row.num("duration")
		s.CoverURL = strings.ReplaceAll(row.str("album_sizable_cover"), "{size}", "240")
		extra = map[string]string{"album_id": row.str("album_id"), "albumId": row.str("album_id"), "audioId": row.str("audio_id"), "audio_id": row.str("audio_id"), "sqhash": row.str("sqhash"), "320hash": row.str("320hash")}
	}
	if sec != nil {
		ms := *sec * 1000
		s.DurationMS = &ms
	}
	err := s.encodeInfo(extra)
	return s, err
}
func (p chartProvider) tracks(ctx context.Context, id string) ([]catalogSong, error) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n < 1 {
		return nil, errors.New("无效的榜单编号")
	}
	return collectChartPages(func(page int) ([]catalogSong, bool, error) {
		data, err := p.request(ctx, n, page)
		if err != nil {
			return nil, false, err
		}
		key, total := "info", "total"
		if p == qqCharts {
			key, total = "songInfoList", "totalNum"
		}
		if _, ok := data[key].([]any); !ok {
			return nil, false, errors.New("榜单歌曲数据缺失")
		}
		var songs []catalogSong
		for _, row := range data.array(key) {
			song, err := p.song(row)
			if err != nil {
				return nil, false, err
			}
			if song.SongID != "" && song.Name != "" {
				songs = append(songs, song)
			}
		}
		more := len(songs) >= chartPageSize
		if count := data.num(total); count != nil {
			end := page * chartPageSize
			if p == qqCharts {
				end = (page-1)*chartPageSize + len(songs)
			}
			more = int64(end) < *count
		}
		return songs, more, nil
	})
}
func collectChartPages(fetch func(int) ([]catalogSong, bool, error)) ([]catalogSong, error) {
	seen := map[string]bool{}
	var result []catalogSong
	for page := 1; ; page++ {
		songs, more, err := fetch(page)
		if err != nil {
			return nil, err
		}
		before := len(result)
		for _, song := range songs {
			if !seen[song.SongID] {
				seen[song.SongID] = true
				result = append(result, song)
			}
		}
		if !more {
			return result, nil
		}
		if before == len(result) {
			return nil, errors.New("榜单未能完整获取，请稍后重试")
		}
	}
}
