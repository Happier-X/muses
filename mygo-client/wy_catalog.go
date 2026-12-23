package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// 目录、详情和封面直接在 MyGo 的异步任务中加载，两端使用相同的响应校验。
func catalogRequest(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Referer", "https://music.163.com/")
	return catalogResponse(req, limit)
}
func catalogResponse(req *http.Request, limit int64) ([]byte, error) {
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36")
	client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 || r.URL.Scheme != "https" {
			return errors.New("目录重定向异常")
		}
		return nil
	}}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("目录请求失败（%d）", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if int64(len(b)) > limit {
		return nil, errors.New("目录响应过大")
	}
	return b, err
}

type catalogObject map[string]any

func (o catalogObject) str(k string) string {
	switch v := o[k].(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	}
	return ""
}
func (o catalogObject) obj(keys ...string) catalogObject {
	for _, k := range keys {
		if v, ok := o[k].(map[string]any); ok {
			return v
		}
	}
	return nil
}
func (o catalogObject) num(keys ...string) *int64 {
	for _, k := range keys {
		if v, e := strconv.ParseInt(o.str(k), 10, 64); e == nil {
			return &v
		}
	}
	return nil
}
func (o catalogObject) number(keys ...string) int64 {
	if v := o.num(keys...); v != nil {
		return *v
	}
	return 0
}

type catalogItem struct {
	ID, Title, CoverURL, UpdateInfo, Creator, Description string
	TrackCount                                            *int
}
type catalogSong struct {
	Platform      string `json:"platform"`
	SongID        string `json:"songId"`
	Name          string `json:"name"`
	Artist        string `json:"artist"`
	Album         string `json:"album"`
	DurationMS    *int64 `json:"durationMs"`
	CoverURL      string `json:"coverUrl"`
	MusicInfoJSON string `json:"musicInfoJson"`
}

func parseWYList(data []byte, field string) ([]catalogObject, error) {
	var root catalogObject
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.UseNumber()
	if !json.Valid(data) || dec.Decode(&root) != nil || root.number("code") != 200 {
		return nil, errors.New("网易云目录暂时不可用")
	}
	if field == "tracks" {
		root = root.obj("result")
	}
	rows, ok := root[field].([]any)
	if !ok {
		return nil, errors.New("目录数据格式异常")
	}
	var items []catalogObject
	for _, row := range rows {
		if item, ok := row.(map[string]any); ok {
			items = append(items, item)
		}
	}
	return items, nil
}

func wyCatalog(data []byte, field string) ([]catalogItem, error) {
	rows, err := parseWYList(data, field)
	if err != nil {
		return nil, err
	}
	var items []catalogItem
	seen := map[string]bool{}
	for _, row := range rows {
		id := strconv.FormatInt(row.number("id"), 10)
		item := catalogItem{ID: id, Title: row.str("name"), CoverURL: row.str("coverImgUrl"), UpdateInfo: row.str("updateFrequency"), Creator: row.obj("creator").str("nickname"), Description: row.str("description")}
		if field == "result" {
			item.CoverURL = row.str("picUrl")
			item.Description = row.str("copywriter")
		}
		if row.number("id") <= 0 || seen[id] || strings.TrimSpace(item.Title) == "" || field != "list" && strings.TrimSpace(item.CoverURL) == "" {
			continue
		}
		if n := row.num("trackCount"); n != nil {
			count := int(*n)
			item.TrackCount = &count
		}
		item.CoverURL = strings.Replace(item.CoverURL, "http://", "https://", 1)
		items = append(items, item)
		seen[id] = true
		if field == "result" && len(items) == 12 || field == "playlists" && len(items) == 30 {
			break
		}
	}
	if len(items) == 0 {
		return nil, errors.New("暂时没有可用目录")
	}
	return items, nil
}

func wyQuality(o catalogObject) string {
	for _, key := range []string{"hr", "sq", "h", "m", "l"} {
		audio := o.obj(key+"Music", key)
		rate := audio.number("bitrate", "br")
		if audio.number("size") <= 0 && rate <= 0 {
			continue
		}
		switch key {
		case "hr":
			return "Hi-Res"
		case "sq":
			return "SQ"
		case "h":
			if rate >= 320000 {
				return "HQ"
			}
		}
		return "标准"
	}
	return "unknown"
}

func wyTracks(data []byte) ([]catalogSong, error) {
	rows, err := parseWYList(data, "tracks")
	if err != nil {
		return nil, err
	}
	var songs []catalogSong
	seen := map[string]bool{}
	for _, row := range rows {
		id := strconv.FormatInt(row.number("id"), 10)
		if row.number("id") <= 0 || seen[id] || strings.TrimSpace(row.str("name")) == "" {
			continue
		}
		seen[id] = true
		album := row.obj("album", "al")
		song := catalogSong{Platform: "wy", SongID: id, Name: row.str("name"), Album: album.str("name"), CoverURL: album.str("picUrl"), DurationMS: row.num("duration", "dt")}
		for _, key := range []string{"artists", "ar"} {
			var names []string
			list, _ := row[key].([]any)
			for _, v := range list {
				if a, ok := v.(map[string]any); ok {
					if name := catalogObject(a).str("name"); strings.TrimSpace(name) != "" {
						names = append(names, name)
					}
				}
			}
			if len(names) > 0 {
				song.Artist = strings.Join(names, "/")
				break
			}
		}
		if err := song.encodeInfo(map[string]string{"albumId": album.str("id"), "originCoverType": strconv.FormatInt(row.number("originCoverType"), 10), "catalogQuality": wyQuality(row)}); err != nil {
			return nil, err
		}
		songs = append(songs, song)
	}
	if len(songs) == 0 {
		return nil, errors.New("歌单或榜单歌曲暂时不可用")
	}
	return songs, nil
}

func (song *catalogSong) encodeInfo(extra map[string]string) error {
	// 保留不同音源使用的标识别名，编号始终用字符串，时长使用秒。
	info := map[string]any{}
	put := func(v string, keys ...string) {
		if v != "" {
			for _, k := range keys {
				info[k] = v
			}
		}
	}
	put(song.SongID, "songmid", "songId", "song_id", "id", "mid", "hash", "fileHash", "FileHash", "copyrightId", "copyright_id", "rid", "audioId")
	put(song.Name, "name", "songName", "title")
	put(song.Artist, "artist", "singer", "artists")
	put(song.Album, "album", "albumName")
	for k, v := range extra {
		if v != "" {
			info[k] = v
		}
	}
	if song.DurationMS != nil {
		info["interval"] = *song.DurationMS / 1000
		info["duration"] = info["interval"]
	}
	encoded, err := json.Marshal(info)
	if err != nil {
		return err
	}
	song.MusicInfoJSON = string(encoded)
	return nil
}
