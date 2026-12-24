package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"muses/mygo-client/internal/preferences"
)

type exploreCache struct{ dir, legacy string }

func catalogStorage(ctx context.Context) exploreCache {
	cfg, err := platformUpdateConfig(ctx)
	if err != nil || cfg.LegacySettings == "" {
		return exploreCache{}
	}
	return exploreCache{filepath.Join(filepath.Dir(cfg.LegacySettings), "explore-v1"), cfg.LegacySettings}
}

type catalogSnapshot[T any] struct {
	UpdatedAt int64
	Items     []T
}

var catalogWrites sync.Mutex

func (c exploreCache) save(key string, data any) {
	if c.dir == "" {
		return
	}
	catalogWrites.Lock()
	defer catalogWrites.Unlock()
	if os.MkdirAll(c.dir, 0700) != nil {
		return
	}
	f, err := os.CreateTemp(c.dir, ".catalog-*")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(data)
	if f.Close() != nil || err != nil || os.Rename(f.Name(), filepath.Join(c.dir, key+".json")) != nil {
		return
	}
	if !strings.HasPrefix(key, "tracks-") {
		return
	}
	files, _ := os.ReadDir(c.dir)
	var tracks []os.FileInfo
	for _, f := range files {
		if strings.HasPrefix(f.Name(), "tracks-") && strings.HasSuffix(f.Name(), ".json") {
			if info, e := f.Info(); e == nil {
				tracks = append(tracks, info)
			}
		}
	}
	sort.Slice(tracks, func(i, j int) bool { return tracks[i].ModTime().After(tracks[j].ModTime()) })
	for i := 20; i < len(tracks); i++ {
		os.Remove(filepath.Join(c.dir, tracks[i].Name()))
	}
}

func cachedExplore[T any](ctx context.Context, c exploreCache, key string, force bool, ttl time.Duration, legacy func() catalogSnapshot[T], fetch func() ([]T, error), notice string) ([]T, string, error) {
	var cache catalogSnapshot[T]
	if c.dir != "" {
		if b, err := os.ReadFile(filepath.Join(c.dir, key+".json")); err != nil || json.Unmarshal(b, &cache) != nil || len(cache.Items) == 0 {
			cache = legacy()
			if len(cache.Items) > 0 {
				c.save(key, cache)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	age := time.Since(time.UnixMilli(cache.UpdatedAt))
	if !force && len(cache.Items) > 0 && age >= 0 && age < ttl {
		return cache.Items, "", nil
	}
	items, err := fetch()
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	if err != nil {
		if len(cache.Items) == 0 {
			return nil, "", err
		}
		return cache.Items, notice, nil
	}
	c.save(key, catalogSnapshot[T]{time.Now().UnixMilli(), items})
	return items, "", nil
}

func (c exploreCache) oldCharts() catalogSnapshot[catalogItem] {
	var raw map[string]json.RawMessage
	json.Unmarshal(preferences.String(c.legacy, "online_chart_catalog_cache"), &raw)
	type oldChart struct{ ChartID, Name, CoverURL, UpdateInfo string }
	var wy struct {
		UpdatedAt int64
		Charts    []oldChart
	}
	if json.Unmarshal(raw["wy"], &wy) != nil {
		json.Unmarshal(raw["wy"], &wy.Charts)
	}
	out := catalogSnapshot[catalogItem]{UpdatedAt: wy.UpdatedAt}
	for _, v := range wy.Charts {
		out.Items = append(out.Items, catalogItem{ID: v.ChartID, Title: v.Name, CoverURL: v.CoverURL, UpdateInfo: v.UpdateInfo})
	}
	return out
}
func (c exploreCache) oldPlaylists() catalogSnapshot[catalogItem] {
	var old struct {
		Items       []catalogItem
		UpdatedAt   int64
		Recommended bool
	}
	if json.Unmarshal(preferences.String(c.legacy, "featured_playlists_v1"), &old) != nil {
		return catalogSnapshot[catalogItem]{}
	}
	if !old.Recommended {
		old.UpdatedAt = 0
	}
	return catalogSnapshot[catalogItem]{old.UpdatedAt, old.Items}
}
func (c exploreCache) oldSongs(id string) catalogSnapshot[catalogSong] {
	var raw map[string]json.RawMessage
	json.Unmarshal(preferences.String(c.legacy, "online_chart_songs_cache"), &raw)
	var old struct {
		UpdatedAt int64
		Songs     []catalogSong
		HasMore   bool
	}
	if json.Unmarshal(raw["wy:"+id], &old) != nil || old.HasMore {
		return catalogSnapshot[catalogSong]{}
	}
	for _, s := range old.Songs {
		if !strings.Contains(s.MusicInfoJSON, `"catalogQuality"`) {
			old.UpdatedAt = 0
			break
		}
	}
	return catalogSnapshot[catalogSong]{old.UpdatedAt, old.Songs}
}

const wyAPI = "https://music.163.com/api/"

func getWYCatalog(ctx context.Context, path, field string) ([]catalogItem, error) {
	data, err := catalogRequest(ctx, wyAPI+path, 8<<20)
	if err != nil {
		return nil, err
	}
	return wyCatalog(data, field)
}

func fetchChartCatalog(ctx context.Context, force bool) ([]chart, string, error) {
	c := catalogStorage(ctx)
	rows, msg, err := cachedExplore(ctx, c, "charts", force, 7*24*time.Hour, c.oldCharts, func() ([]catalogItem, error) {
		return getWYCatalog(ctx, "toplist", "list")
	}, "榜单更新失败，正在显示缓存")
	var result []chart
	for _, v := range rows {
		result = append(result, chart{ID: v.ID, Name: v.Title, UpdateInfo: v.UpdateInfo, CoverID: catalogCoverID(v.CoverURL)})
	}
	return result, msg, err
}
func fetchPlaylists(ctx context.Context, force bool) ([]recommendedPlaylist, string, error) {
	c := catalogStorage(ctx)
	rows, msg, err := cachedExplore(ctx, c, "playlists", force, 6*time.Hour, c.oldPlaylists, func() ([]catalogItem, error) {
		return getWYCatalog(ctx, "personalized/playlist?limit=12", "result")
	}, "推荐歌单更新失败，正在显示缓存")
	var result []recommendedPlaylist
	for _, v := range rows {
		result = append(result, recommendedPlaylist{ID: v.ID, Title: v.Title, Creator: v.Creator, TrackCount: v.TrackCount, CoverID: catalogCoverID(v.CoverURL)})
	}
	return result, msg, err
}

func (c exploreCache) trackTTL(id string) time.Duration {
	const day = 24 * time.Hour
	var charts catalogSnapshot[catalogItem]
	if c.dir != "" {
		data, _ := os.ReadFile(filepath.Join(c.dir, "charts.json"))
		if json.Unmarshal(data, &charts) != nil {
			charts = c.oldCharts()
		}
	}
	for _, v := range charts.Items {
		if v.ID != id {
			continue
		}
		info := strings.ToLower(v.UpdateInfo)
		if strings.Contains(info, "月") || strings.Contains(info, "month") {
			return 30 * day
		}
		if strings.Contains(info, "周") || strings.Contains(info, "week") {
			return 7 * day
		}
	}
	return day
}

func fetchCollection(ctx context.Context, id string, force bool, out *searchPage) error {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n < 1 || strconv.FormatInt(n, 10) != id {
		return errors.New("无效的歌单或榜单编号")
	}
	c := catalogStorage(ctx)
	songs, msg, err := cachedExplore(ctx, c, "tracks-"+id, force, c.trackTTL(id), func() catalogSnapshot[catalogSong] { return c.oldSongs(id) }, func() ([]catalogSong, error) {
		data, err := catalogRequest(ctx, wyAPI+"playlist/detail?id="+id, 32<<20)
		if err != nil {
			return nil, err
		}
		return wyTracks(data)
	}, "歌曲更新失败，正在显示缓存")
	if err != nil {
		return err
	}
	var registration struct{ PageID string }
	if err := call(ctx, "/explore/publish", map[string]any{"songs": songs}, &registration); err != nil {
		return err
	}
	if registration.PageID == "" {
		return errors.New("歌单登记失败，请刷新后重试")
	}
	*out = searchPage{PageID: registration.PageID, Songs: appendCatalog(nil, songs)}
	if strings.TrimSpace(msg) != "" {
		out.Messages = append(out.Messages, struct{ Text string }{msg})
	}
	return nil
}

const catalogPrefix = "catalog-cover:"

func catalogCoverID(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || !strings.HasSuffix(strings.ToLower(u.Hostname()), ".music.126.net") || u.Port() != "" || u.Scheme != "https" && u.Scheme != "http" {
		return ""
	}
	u.Scheme = "https"
	return catalogPrefix + u.String()
}

func loadCover(ctx context.Context, id string) ([]byte, error) {
	if strings.HasPrefix(id, catalogPrefix) {
		raw := strings.TrimPrefix(id, catalogPrefix)
		if catalogCoverID(raw) != id {
			return nil, errors.New("封面地址无效")
		}
		return catalogRequest(ctx, raw, 16<<20)
	}
	return loadPlatformCover(ctx, id)
}
