package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
)

type syncSource struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	URL      string  `json:"url"`
	Path     *string `json:"path"`
	Username *string `json:"username"`
}
type syncScript struct {
	ID        string  `json:"id"`
	Source    string  `json:"source"`
	Enabled   bool    `json:"enabled"`
	SourceURL *string `json:"sourceUrl"`
}
type syncTrack struct {
	ID         string  `json:"id"`
	SourceID   string  `json:"sourceId"`
	Path       string  `json:"path"`
	Title      string  `json:"title"`
	Artist     *string `json:"artist"`
	Album      *string `json:"album"`
	DurationMs int64   `json:"durationMs"`
	CoverURI   *string `json:"coverUri"`
	Online     bool    `json:"online"`
}
type syncOnline struct {
	SourceID   string  `json:"sourceId"`
	Path       string  `json:"path"`
	Artist     *string `json:"artist"`
	Album      *string `json:"album"`
	DurationMs int64   `json:"durationMs"`
}
type syncHistory struct {
	SongID      string      `json:"songId"`
	Title       string      `json:"title"`
	Subtitle    string      `json:"subtitle"`
	CoverURI    *string     `json:"coverUri"`
	PlayedAt    int64       `json:"playedAt"`
	OnlineTrack *syncOnline `json:"onlineTrack"`
}
type syncSongCount struct {
	SongID    string  `json:"songId"`
	Title     string  `json:"title"`
	Subtitle  string  `json:"subtitle"`
	CoverURI  *string `json:"coverUri"`
	PlayCount int64   `json:"playCount"`
}
type syncDay struct {
	ListenMs  int64 `json:"listenMs"`
	PlayCount int64 `json:"playCount"`
}
type syncStats struct {
	Days           map[string]syncDay       `json:"days"`
	Songs          map[string]syncSongCount `json:"songs"`
	TotalListenMs  int64                    `json:"totalListenMs"`
	TotalPlayCount int64                    `json:"totalPlayCount"`
}
type syncSnapshot struct {
	Version     int                    `json:"version"`
	DeviceID    string                 `json:"deviceId"`
	UpdatedAt   int64                  `json:"updatedAt"`
	Preferences syncFields[any]        `json:"preferences"`
	Sources     syncFields[syncSource] `json:"sources"`
	Scripts     syncFields[syncScript] `json:"scripts"`
	Tracks      []syncTrack            `json:"tracks"`
	History     []syncHistory          `json:"history"`
	Stats       syncStats              `json:"stats"`
}

type syncValue[T any] struct {
	Value     T      `json:"value"`
	ChangedAt int64  `json:"changedAt"`
	DeviceID  string `json:"deviceId"`
}
type syncFields[T any] map[string]syncValue[T]

// 设备快照与旧版 JSON 共用同一格式。时间戳采用毫秒，来源标识不包含本机数据库编号。
func syncHash(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }
func strValue(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
func (s syncSource) key() string {
	return "webdav-" + syncHash(strings.TrimRight(strings.TrimSpace(s.URL), "/")+"|"+strings.Trim(strValue(s.Path), "/")+"|"+strValue(s.Username))
}
func syncURL(value string) bool {
	u, err := url.Parse(value)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(value, "?# \r\n\t\\")
}
func syncCover(v *string) *string {
	if v != nil && syncURL(*v) {
		return v
	}
	return nil
}

var syncPreferenceKeys = []string{
	"builtin_lx_sources_enabled", "mini_player_lyrics_enabled", "notification_lyrics_enabled",
	"cover_content_color_enabled", "lyric_translation_enabled", "lyric_romanization_enabled",
	"online_preferred_quality", "download_quality",
}

func validSyncPreference(key string, v any) bool {
	if !slices.Contains(syncPreferenceKeys, key) {
		return false
	}
	if key == "online_preferred_quality" || key == "download_quality" {
		s, ok := v.(string)
		return ok && len(utf16.Encode([]rune(s))) < 100
	}
	_, ok := v.(bool)
	return ok
}

var syncScriptID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
var syncDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func validSyncFields[T any](values syncFields[T], latest int64, check func(string, T) bool) bool {
	for k, v := range values {
		if v.ChangedAt < 0 || v.ChangedAt > latest || !devicePattern.MatchString(v.DeviceID) || !check(k, v.Value) {
			return false
		}
	}
	return true
}
func (s syncSnapshot) validate(id string, now int64) error {
	bad := errors.New("同步数据格式异常，请检查远端设备文件")
	if s.Version != 1 {
		return errors.New("同步数据版本不兼容")
	}
	if s.DeviceID != id || !devicePattern.MatchString(id) {
		return errors.New("远端设备标识不一致")
	}
	latest := now + 300000
	if s.UpdatedAt < 0 || s.UpdatedAt > latest || len(s.Tracks) > 100000 || len(s.History) > 100000 {
		return bad
	}
	if !validSyncFields(s.Preferences, latest, validSyncPreference) ||
		!validSyncFields(s.Sources, latest, func(id string, v syncSource) bool { return v.ID == id && v.key() == id && syncURL(v.URL) }) ||
		!validSyncFields(s.Scripts, latest, func(id string, v syncScript) bool {
			return v.ID == id && syncScriptID.MatchString(id) && len(v.Source) <= 8000000 && len(utf16.Encode([]rune(v.Source))) <= 2000000
		}) {
		return bad
	}
	valid := func(ms, count int64) bool { return ms >= 0 && ms <= 3200000000000 && count >= 0 && count <= 100000000 }
	if !valid(s.Stats.TotalListenMs, s.Stats.TotalPlayCount) || len(s.Stats.Days) > 1100 || len(s.Stats.Songs) > 300 {
		return bad
	}
	for date, d := range s.Stats.Days {
		if !syncDate.MatchString(date) || !valid(d.ListenMs, d.PlayCount) {
			return bad
		}
	}
	for k, v := range s.Stats.Songs {
		if k == "" || k != v.SongID || !valid(0, v.PlayCount) {
			return bad
		}
	}
	for _, h := range s.History {
		if h.SongID == "" || h.PlayedAt < 0 || h.PlayedAt > latest {
			return bad
		}
		if t := h.OnlineTrack; t != nil && (!strings.HasPrefix(t.Path, "muslx://") || t.DurationMs < 0) {
			return bad
		}
	}
	for _, t := range s.Tracks {
		if t.DurationMs < 0 {
			return bad
		}
		if t.Online {
			if !strings.HasPrefix(t.ID, "online:") || !strings.HasPrefix(t.Path, "muslx://") {
				return bad
			}
		} else {
			src, ok := s.Sources[t.SourceID]
			if !ok || !syncURL(t.Path) || !strings.HasPrefix(t.Path, strings.TrimRight(src.Value.URL, "/")+"/") || stableSongID(t.SourceID, t.Path) != t.ID {
				return bad
			}
		}
	}
	return nil
}

func stampFields[T any](values map[string]T, baseline syncFields[T], now int64, device string) syncFields[T] {
	result := syncFields[T]{}
	for k, v := range values {
		if old, ok := baseline[k]; ok {
			a, _ := json.Marshal(v)
			b, _ := json.Marshal(old.Value)
			if string(a) == string(b) {
				result[k] = old
				continue
			}
		}
		result[k] = syncValue[T]{v, now, device}
	}
	return result
}
func mergeFields[T any](dst, src syncFields[T]) {
	for k, v := range src {
		old, ok := dst[k]
		if !ok || v.ChangedAt > old.ChangedAt || v.ChangedAt == old.ChangedAt && v.DeviceID > old.DeviceID {
			dst[k] = v
		}
	}
}
func mappedSyncID(ids map[string]string, id string) string {
	if mapped, ok := ids[id]; ok {
		return mapped
	}
	return id
}
func (s syncStats) remap(ids map[string]string) syncStats {
	songs := map[string]syncSongCount{}
	for _, k := range slices.Sorted(maps.Keys(s.Songs)) {
		song := s.Songs[k]
		key := mappedSyncID(ids, k)
		song.SongID = key
		song.CoverURI = syncCover(song.CoverURI)
		if old, ok := songs[key]; ok {
			old.PlayCount = min(int64(2147483647), old.PlayCount+song.PlayCount)
			song = old
		}
		songs[key] = song
	}
	s.Songs = songs
	if s.Days == nil {
		s.Days = map[string]syncDay{}
	}
	return s
}

// 每台设备只上传自己的统计贡献。关闭的类别沿用本设备上次上传的值。
func mergeSync(local, own syncSnapshot, remote []syncSnapshot, sel webdavSyncSelection) syncSnapshot {
	out := syncSnapshot{Version: 1, DeviceID: local.DeviceID, UpdatedAt: local.UpdatedAt, Preferences: syncFields[any]{}, Sources: syncFields[syncSource]{}, Scripts: syncFields[syncScript]{}, Tracks: []syncTrack{}, History: []syncHistory{}, Stats: own.Stats}
	if sel.Stats {
		out.Stats = local.Stats
	}
	out.Stats = out.Stats.remap(nil)
	if !sel.Preferences {
		mergeFields(out.Preferences, own.Preferences)
	}
	if !sel.Sources {
		mergeFields(out.Sources, own.Sources)
		mergeFields(out.Scripts, own.Scripts)
	}
	all := append(slices.Clone(remote), local)
	history := map[string]syncHistory{}
	for _, s := range all {
		if sel.Preferences {
			mergeFields(out.Preferences, s.Preferences)
		}
		if sel.Sources {
			mergeFields(out.Sources, s.Sources)
			mergeFields(out.Scripts, s.Scripts)
		}
		if sel.History {
			for _, h := range s.History {
				if h.PlayedAt < local.UpdatedAt-int64(183*24*time.Hour/time.Millisecond) {
					continue
				}
				if prev, ok := history[h.SongID]; !ok || prev.PlayedAt < h.PlayedAt {
					h.CoverURI = syncCover(h.CoverURI)
					history[h.SongID] = h
				}
			}
		}
	}
	if sel.History {
		for _, h := range history {
			out.History = append(out.History, h)
		}
		slices.SortFunc(out.History, func(a, b syncHistory) int {
			if a.PlayedAt > b.PlayedAt {
				return -1
			}
			if a.PlayedAt < b.PlayedAt {
				return 1
			}
			return strings.Compare(a.SongID, b.SongID)
		})
	} else {
		out.History = append(out.History, own.History...)
	}
	needed := map[string]bool{}
	for _, h := range out.History {
		needed[h.SongID] = true
	}
	for k := range out.Stats.Songs {
		needed[k] = true
	}
	for _, s := range all {
		for _, t := range s.Tracks {
			_, ok := out.Sources[t.SourceID]
			if needed[t.ID] && (t.Online || ok) {
				t.CoverURI = syncCover(t.CoverURI)
				out.Tracks = append(out.Tracks, t)
				delete(needed, t.ID)
			}
		}
	}
	return out
}
