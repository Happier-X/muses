package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"time"

	"muses/mygo-client/internal/preferences"
)

type recProfile struct {
	count                                         int
	sources, artists, albums, samples, exclusions []string
	owned, recent                                 recIndex
	known                                         map[string]bool
	weights                                       map[string]float64
}
type recLibrarySong struct {
	title, artist, album, source string
	version                      int
}
type recPlay struct {
	SongID, Title, Subtitle string
	PlayedAt                json.Number
	OnlineTrack             *struct{ Artist string }
}
type recCount struct {
	title, subtitle string
	count           int
}
type recDownload struct {
	Status string
	Track  struct{ Title, Artist string }
}

func knownRecArtist(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "unknown", "unknown artist", "未知艺术家", "未知歌手", "佚名", "群星", "various artists", "<unknown>":
		return false
	}
	return true
}

var recTrackNumber = regexp.MustCompile(`^\d{1,3}\s*[.、-]\s*`)
var recSeparator = regexp.MustCompile(`\s+[-–—]\s+`)

func (p *recProfile) own(row recLibrarySong) {
	if row.source != "LOCAL" && row.source != "WEBDAV" {
		return
	}
	p.owned.add(recID(row.title, row.artist))
	if row.version != 0 || row.artist != "" {
		return
	}
	parts := recSeparator.Split(recTrackNumber.ReplaceAllString(row.title, ""), -1)
	if len(parts) == 2 && strings.TrimSpace(parts[0]) != "" && strings.TrimSpace(parts[1]) != "" {
		p.owned.add(recID(parts[0], parts[1]))
		p.owned.add(recID(parts[1], parts[0]))
	}
}
func recTop(counts map[string]int, limit int, format string) []string {
	keys := slices.Sorted(maps.Keys(counts))
	slices.SortStableFunc(keys, func(a, b string) int { return counts[b] - counts[a] })
	keys = keys[:min(limit, len(keys))]
	for i, k := range keys {
		keys[i] = fmt.Sprintf(format, k, counts[k])
	}
	return keys
}
func recDisplay(title, artist string) string {
	if artist == "" {
		return title
	}
	return title + " - " + artist
}
func makeRecProfile(library map[string]recLibrarySong) recProfile {
	p := recProfile{count: len(library), owned: recIndex{}, recent: recIndex{}, known: map[string]bool{}, weights: map[string]float64{}}
	artists, albums, sources := map[string]int{}, map[string]int{}, map[string]int{}
	samples := map[string]bool{}
	for _, row := range library {
		p.own(row)
		if knownRecArtist(row.artist) {
			artists[row.artist]++
			if key := recName(row.artist); key != "" {
				p.known[key] = true
			}
		}
		if row.album != "" {
			albums[row.album]++
		}
		switch row.source {
		case "LOCAL":
			sources["本地"]++
		case "WEBDAV":
			sources["WebDAV"]++
		case "ONLINE":
			sources["在线"]++
		}
		if row.title != "" {
			samples[recDisplay(row.title, row.artist)] = true
		}
	}
	for k := range samples {
		p.samples = append(p.samples, k)
	}
	rand.Shuffle(len(p.samples), func(i, j int) { p.samples[i], p.samples[j] = p.samples[j], p.samples[i] })
	p.samples = p.samples[:min(len(p.samples), 60)]
	p.artists = recTop(artists, 30, "%s(%d)")
	p.albums = recTop(albums, 12, "%s(%d)")
	p.sources = recTop(sources, 3, "%s %d 首")
	return p
}
func recSubtitleArtist(value string) string {
	a, _, ok := strings.Cut(value, " - ")
	if !ok {
		return ""
	}
	return strings.TrimSpace(a)
}

// 近期收听和播放频率只参与本机筛选与排序，不随提示词上传。
func (p *recProfile) listen(library map[string]recLibrarySong, history []recPlay, stats map[string]recCount, now int64) {
	entries := map[string]recPlay{}
	ids := map[string]bool{}
	for _, h := range history {
		at, err := h.PlayedAt.Int64()
		if err != nil || at > now+300000 || at < now-183*86400000 {
			continue
		}
		prev, _ := entries[h.SongID].PlayedAt.Int64()
		if at > prev {
			entries[h.SongID] = h
			ids[h.SongID] = true
		}
	}
	for k := range stats {
		ids[k] = true
	}
	weights := map[recIdentity]float64{}
	for id := range ids {
		row, h, stat := library[id], entries[id], stats[id]
		title, artist := row.title, row.artist
		if title == "" {
			title = h.Title
		}
		if title == "" {
			title = stat.title
		}
		if artist == "" {
			if h.OnlineTrack != nil {
				artist = h.OnlineTrack.Artist
			} else {
				artist = recSubtitleArtist(h.Subtitle)
			}
		}
		if artist == "" {
			artist = recSubtitleArtist(stat.subtitle)
		}
		if title == "" || !knownRecArtist(artist) {
			continue
		}
		days := math.Inf(1)
		if played, err := h.PlayedAt.Int64(); err == nil {
			days = max(0, float64(now-played)/86400000)
		}
		count := min(25, max(0, stat.count))
		weight := math.Log1p(float64(count))
		if days > 90 {
			weight *= 0.35
		}
		recent := 0.5
		if count > 0 {
			recent = 2
		}
		weight += recent * math.Exp(-days/14)
		key := recID(title, artist)
		if days <= 7 {
			p.recent.add(key)
		}
		if weight > weights[key] && key.artist != "" {
			weights[key] = weight
		}
	}
	byArtist := map[string][]float64{}
	for k, v := range weights {
		byArtist[k.artist] = append(byArtist[k.artist], v)
	}
	for artist, values := range byArtist {
		slices.Sort(values)
		for _, v := range values[max(0, len(values)-3):] {
			p.weights[artist] += v
		}
		p.known[artist] = true
	}
}
func recStats(data preferences.Snapshot) map[string]recCount {
	counts := map[string]recCount{}
	var local storedStats
	var remote orderedValues[storedStats]
	_ = json.Unmarshal([]byte(data.String("play_stats")), &local)
	_ = json.Unmarshal([]byte(data.String("sync_remote_play_stats")), &remote)
	add := func(s storedStats) {
		for _, song := range s.device().Songs {
			old := counts[song.SongID]
			if old.title == "" {
				old.title, old.subtitle = song.Title, song.Subtitle
			}
			old.count = min(25, old.count+min(song.PlayCount, 25))
			counts[song.SongID] = old
		}
	}
	add(local)
	for _, d := range remote {
		add(d.value)
	}
	return counts
}
func readRecProfile(ctx context.Context) (recProfile, []recDownload, error) {
	library := map[string]recLibrarySong{}
	err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT id,title,coalesce(artist,''),coalesce(albumTitle,''),sourceType,tagsVersion FROM songs WHERE missing=0")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var row recLibrarySong
			if err := rows.Scan(&id, &row.title, &row.artist, &row.album, &row.source, &row.version); err != nil {
				return err
			}
			row.title, row.artist, row.album = strings.TrimSpace(row.title), strings.TrimSpace(row.artist), strings.TrimSpace(row.album)
			library[id] = row
		}
		return rows.Err()
	})
	if err != nil {
		return recProfile{}, nil, err
	}
	p := makeRecProfile(library)
	cfg, err := platformUpdateConfig(ctx)
	if err != nil {
		return p, nil, err
	}
	if data, e := readListening(ctx, cfg.LegacySettings, "recent_plays", "play_stats", "sync_remote_play_stats"); e == nil {
		var history struct{ Entries []recPlay }
		_ = json.Unmarshal([]byte(data.String("recent_plays")), &history)
		p.listen(library, history.Entries, recStats(data), time.Now().UnixMilli())
	}
	prefs, err := preferences.Load(cfg.LegacySettings, "download_queue_v1")
	if err != nil {
		return p, nil, err
	}
	var downloads []recDownload
	if raw := prefs.String("download_queue_v1"); raw != "" {
		err = json.Unmarshal([]byte(raw), &downloads)
	}
	return p, downloads, err
}

func (p recProfile) withPool(pool recommendationPool) recProfile {
	p.owned = maps.Clone(p.owned)
	for k, v := range p.owned {
		p.owned[k] = maps.Clone(v)
	}
	p.weights = maps.Clone(p.weights)
	var liked []string
	for i, f := range pool.Feedback {
		id := recID(f.Name, f.Artist)
		p.owned.add(id)
		if f.Liked {
			if id.artist != "" {
				p.weights[id.artist] += 3
			}
			liked = append(liked, recDisplay(f.Name, f.Artist))
		}
		if i >= len(pool.Feedback)-80 {
			p.exclusions = append(p.exclusions, recDisplay(f.Name, f.Artist))
		}
	}
	for _, t := range pool.Tracks {
		p.owned.add(recID(t.Name, t.Artist))
		p.exclusions = append(p.exclusions, recDisplay(t.Name, t.Artist))
	}
	p.samples = append(slices.Clone(liked[max(0, len(liked)-20):]), p.samples...)
	p.samples = p.samples[:min(60, len(p.samples))]
	return p
}
func (p recProfile) prompt(n int) string {
	var text strings.Builder
	fmt.Fprintf(&text, "【曲库统计】\n共 %d 首\n", p.count)
	for _, part := range []struct {
		title string
		items []string
	}{{"来源分布", p.sources}, {"高频歌手", p.artists}, {"高频专辑", p.albums}} {
		if len(part.items) > 0 {
			fmt.Fprintln(&text, part.title, strings.Join(part.items, "，"))
		}
	}
	for _, part := range []struct {
		title string
		items []string
	}{{"曲库抽样曲目", p.samples}, {"不要推荐已展示或已反馈的作品", p.exclusions}} {
		if len(part.items) > 0 {
			fmt.Fprintf(&text, "【%s】\n- %s\n", part.title, strings.Join(part.items, "\n- "))
		}
	}
	fmt.Fprintf(&text, "请推荐 %d 首歌曲，只输出 JSON 数组。", n)
	return text.String()
}
