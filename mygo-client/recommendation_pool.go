package main

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"muses/mygo-client/internal/preferences"
)

const recommendationLimit = 20
const poolKey = "ai_daily_recommend"

var recommendationLock sync.Mutex
var refillLock sync.Mutex

type suggestion struct {
	Name   string `json:"name"`
	Artist string `json:"artist"`
	Reason string `json:"reason"`
}
type recommendedTrack struct {
	catalogSong
	Suggestion suggestion `json:"suggestion"`
}
type recommendationFeedback struct {
	Name   string `json:"name"`
	Artist string `json:"artist"`
	Liked  bool   `json:"liked"`
}
type recommendationSnapshot struct {
	Day       string             `json:"day"`
	Version   int                `json:"algorithmVersion"`
	Tracks    []recommendedTrack `json:"tracks"`
	Suggested int                `json:"suggested"`
	Unmatched []suggestion       `json:"unmatched"`
}
type poolEnvelope struct {
	Version  int                      `json:"version"`
	Snapshot string                   `json:"snapshot"`
	Feedback []recommendationFeedback `json:"feedback"`
}
type recommendationPool struct {
	recommendationSnapshot
	Feedback []recommendationFeedback
}

// 早期版本直接保存每日快照，后续版本在外层添加反馈和版本号。
func decodePool(raw string) (recommendationPool, error) {
	var pool recommendationPool
	if raw == "" {
		return pool, nil
	}
	var env poolEnvelope
	invalid := errors.New("推荐数据格式异常，已保留原记录")
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		return pool, invalid
	}
	if env.Version > 1 || env.Version < 0 {
		return pool, errors.New("推荐数据版本不兼容")
	}
	if env.Snapshot != "" {
		pool.Feedback = env.Feedback
		raw = env.Snapshot
	}
	var snap recommendationSnapshot
	if json.Unmarshal([]byte(raw), &snap) != nil || snap.Day == "" || snap.Tracks == nil || snap.Version > 2 {
		return pool, invalid
	}
	if snap.Version == 2 {
		pool.recommendationSnapshot = snap
	}
	return pool, nil
}
func (p recommendationPool) encode() (string, error) {
	p.Day, p.Version = "persistent", 2
	if p.Tracks == nil {
		p.Tracks = []recommendedTrack{}
	}
	if p.Unmatched == nil {
		p.Unmatched = []suggestion{}
	}
	if p.Feedback == nil {
		p.Feedback = []recommendationFeedback{}
	}
	snapshot, err := json.Marshal(p.recommendationSnapshot)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(poolEnvelope{1, string(snapshot), p.Feedback})
	return string(data), err
}
func legacyPoolData(ctx context.Context) (string, error) {
	cfg, err := platformUpdateConfig(ctx)
	if err != nil {
		return "", err
	}
	data, err := preferences.Load(cfg.LegacySettings, poolKey)
	return data.String(poolKey), err
}
func loadPool(ctx context.Context) (recommendationPool, error) {
	raw, err := poolData(ctx)
	if err != nil {
		return recommendationPool{}, err
	}
	return decodePool(raw)
}

// 填充候选时不持锁。写入前重新读取，以保留等待期间的无感反馈。
func editPool(ctx context.Context, edit func(*recommendationPool) bool) (recommendationPool, error) {
	recommendationLock.Lock()
	defer recommendationLock.Unlock()
	for range 3 {
		if err := ctx.Err(); err != nil {
			return recommendationPool{}, err
		}
		raw, err := poolData(ctx)
		if err != nil {
			return recommendationPool{}, err
		}
		pool, err := decodePool(raw)
		if err != nil || !edit(&pool) {
			return pool, err
		}
		encoded, err := pool.encode()
		if err != nil || encoded == raw {
			return pool, err
		}
		saved, err := storePool(ctx, raw, encoded)
		if err != nil {
			return recommendationPool{}, err
		}
		if saved {
			return pool, nil
		}
	}
	return recommendationPool{}, errors.New("推荐列表已更新，请刷新后重试")
}

var recBrackets = regexp.MustCompile(`[（(\[][^）)\]]*[）)\]]`)

func recLetters(value string) string {
	return strings.Map(func(c rune) rune {
		if unicode.IsLetter(c) || unicode.IsDigit(c) {
			return unicode.ToLower(c)
		}
		return -1
	}, value)
}
func recName(value string) string {
	if strings.ContainsAny(value, "（([") {
		value = recBrackets.ReplaceAllString(value, "")
	}
	return recLetters(value)
}

type recIdentity struct{ title, artist string }

func recID(title, artist string) recIdentity { return recIdentity{recName(title), recName(artist)} }
func recArtistMatch(x, y string) bool        { return strings.Contains(x, y) || strings.Contains(y, x) }
func (a recIdentity) matches(b recIdentity) bool {
	return a.title == b.title && recArtistMatch(a.artist, b.artist)
}

// 大部分歌名只有一位歌手，出现同名的其他歌手时再建立集合。
type recArtists struct {
	first  string
	others map[string]bool
}
type recIndex map[string]recArtists

func (idx recIndex) add(id recIdentity) {
	if id.title == "" {
		return
	}
	artists, ok := idx[id.title]
	if !ok {
		idx[id.title] = recArtists{first: id.artist}
	} else if artists.first != id.artist {
		if artists.others == nil {
			artists.others = make(map[string]bool)
			idx[id.title] = artists
		}
		artists.others[id.artist] = true
	}
}
func (idx recIndex) contains(id recIdentity, strict bool) bool {
	artists, ok := idx[id.title]
	if !ok {
		return false
	}
	if artists.first == "" || id.artist == "" || artists.first == id.artist || artists.others[id.artist] || artists.others[""] {
		return true
	}
	if strict {
		return false
	}
	if recArtistMatch(artists.first, id.artist) {
		return true
	}
	for a := range artists.others {
		if recArtistMatch(a, id.artist) {
			return true
		}
	}
	return false
}
func (p *recommendationPool) respond(name, artist string, liked bool) {
	id := recID(name, artist)
	p.Feedback = slices.DeleteFunc(p.Feedback, func(f recommendationFeedback) bool { return id.matches(recID(f.Name, f.Artist)) })
	p.Feedback = append(p.Feedback, recommendationFeedback{name, artist, liked})
	p.Tracks = slices.DeleteFunc(p.Tracks, func(t recommendedTrack) bool { return id.matches(recID(t.Name, t.Artist)) })
}
func (p *recommendationPool) merge(batch recommendationSnapshot, profile recProfile) bool {
	excluded := recIndex{}
	for _, f := range p.Feedback {
		excluded.add(recID(f.Name, f.Artist))
	}
	seen := map[recIdentity]bool{}
	tracks := []recommendedTrack{}
	for _, list := range [][]recommendedTrack{p.Tracks, batch.Tracks} {
		for _, t := range list {
			if len(tracks) == recommendationLimit {
				break
			}
			key := recID(t.Name, t.Artist)
			if key.title == "" || seen[key] || excluded.contains(key, false) || profile.owned.contains(key, false) {
				continue
			}
			seen[key] = true
			tracks = append(tracks, t)
		}
	}
	changed := batch.Suggested > 0 || !reflect.DeepEqual(p.Tracks, tracks) && len(p.Tracks)+len(tracks) > 0
	p.Tracks = tracks
	if batch.Suggested > 0 {
		p.Suggested += batch.Suggested
		p.Unmatched = batch.Unmatched
	}
	return changed
}
func (p recommendationPool) list(preview *favoriteIndex) ([]catalogSong, map[string]string) {
	rows := []catalogSong{}
	reasons := map[string]string{}
	for _, t := range p.Tracks {
		if preview != nil && preview.contains(t.displaySong()) {
			continue
		}
		rows = append(rows, t.catalogSong)
		if t.Suggestion.Reason != "" {
			reasons["online:"+t.Platform+":"+t.SongID] = t.Suggestion.Reason
		}
		if preview != nil && len(rows) == 3 {
			break
		}
	}
	return rows, reasons
}
func recommendationList(ctx context.Context, preview bool) (recommendedSongs, error) {
	var result recommendedSongs
	pool, err := loadPool(ctx)
	if err != nil || len(pool.Tracks) == 0 {
		return result, err
	}
	var fixed *favoriteIndex
	if preview {
		index, err := fixedFavorites(ctx)
		if err != nil {
			return result, err
		}
		fixed = &index
	}
	rows, reasons := pool.list(fixed)
	if len(rows) == 0 {
		return result, nil
	}
	group := ""
	if preview {
		group = "preview"
	}
	pageID, err := registerCatalog(ctx, group, "", rows)
	if err != nil {
		return result, err
	}
	return recommendedSongs{pageID, appendCatalog(nil, rows), reasons}, nil
}
func dismissRecommendation(ctx context.Context, id string) error {
	_, err := editPool(ctx, func(p *recommendationPool) bool {
		for _, t := range p.Tracks {
			if "online:"+t.Platform+":"+t.SongID == id {
				p.respond(t.Name, t.Artist, false)
				return true
			}
		}
		return false
	})
	return err
}
