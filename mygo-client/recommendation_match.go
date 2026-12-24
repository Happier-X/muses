package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
)

func parseSuggestions(text string) []suggestion {
	i, j := strings.IndexByte(text, '['), strings.LastIndexByte(text, ']')
	if i < 0 || j <= i {
		return nil
	}
	var values []any
	if json.Unmarshal([]byte(text[i:j+1]), &values) != nil {
		return nil
	}
	seen := map[recIdentity]bool{}
	var result []suggestion
	for _, raw := range values {
		var item suggestion
		switch value := raw.(type) {
		case map[string]any:
			field := func(keys ...string) string {
				for _, key := range keys {
					if s, ok := value[key].(string); ok {
						return strings.TrimSpace(s)
					}
				}
				return ""
			}
			item = suggestion{field("name", "title", "song"), field("artist", "singer"), field("reason")}
		case string:
			value = strings.TrimSpace(value)
			index := strings.LastIndex(value, " - ")
			if index <= 0 {
				index = strings.LastIndex(value, "-")
			}
			if index > 0 {
				item.Name = strings.TrimSpace(value[:index])
				item.Artist = strings.TrimLeft(value[index:], "- ")
			} else {
				item.Name = value
			}
		default:
			continue
		}
		key := recID(item.Name, item.Artist)
		if key.title != "" && !seen[key] {
			seen[key] = true
			result = append(result, item)
		}
	}
	return result
}

type recLookup func(context.Context, string, string) ([]catalogSong, error)

func recCandidates(ctx context.Context, platform, term string) ([]catalogSong, error) {
	var page providerPage
	err := call(ctx, "/explore/provider", map[string]any{"platform": platform, "keyword": term, "page": 1, "pageSize": 10, "candidatesOnly": true}, &page)
	return page.Songs, err
}
func matchRecommendation(ctx context.Context, lookup recLookup, platforms []string, item suggestion) (catalogSong, bool) {
	name, artist := recLetters(item.Name), recName(item.Artist)
	if name == "" {
		return catalogSong{}, false
	}
	term := strings.TrimSpace(item.Name + " " + item.Artist)
	lookupOne := func(platform string, timeout time.Duration) catalogSong {
		request, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		rows, err := lookup(request, platform, term)
		if err != nil || request.Err() != nil {
			return catalogSong{}
		}
		for _, s := range rows {
			if s.Platform != platform || s.SongID == "" || recLetters(s.Name) != name {
				continue
			}
			actual := recName(s.Artist)
			if artist == "" || actual != "" && recArtistMatch(artist, actual) {
				return s
			}
		}
		return catalogSong{}
	}
	if slices.Contains(platforms, "wy") {
		if match := lookupOne("wy", 3*time.Second); match.SongID != "" {
			return match, true
		}
	}
	if ctx.Err() != nil {
		return catalogSong{}, false
	}
	results := make([]catalogSong, len(platforms))
	var wg sync.WaitGroup
	for i, p := range platforms {
		if p != "wy" {
			wg.Go(func() { results[i] = lookupOne(p, 4*time.Second) })
		}
	}
	wg.Wait()
	for _, r := range results {
		if r.SongID != "" {
			return r, true
		}
	}
	return catalogSong{}, false
}

// 每首至多等待八秒，按建议顺序收集，失败的候选不会阻塞整批。
func matchBatch(ctx context.Context, lookup recLookup, platforms []string, suggestions []suggestion) (recommendationSnapshot, error) {
	matches := make([]catalogSong, len(suggestions))
	jobs := make(chan int, len(suggestions))
	for i := range suggestions {
		jobs <- i
	}
	close(jobs)
	var wg sync.WaitGroup
	for range min(len(suggestions), 4) {
		wg.Go(func() {
			for i := range jobs {
				if ctx.Err() != nil {
					return
				}
				request, cancel := context.WithTimeout(ctx, 8*time.Second)
				result, ok := matchRecommendation(request, lookup, platforms, suggestions[i])
				if ok && request.Err() == nil {
					matches[i] = result
				}
				cancel()
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return recommendationSnapshot{}, ctx.Err()
	}
	batch := recommendationSnapshot{Suggested: len(suggestions)}
	seen := map[[2]string]bool{}
	for i, song := range matches {
		if song.SongID == "" {
			batch.Unmatched = append(batch.Unmatched, suggestions[i])
			continue
		}
		key := [2]string{song.Platform, song.SongID}
		if !seen[key] {
			seen[key] = true
			batch.Tracks = append(batch.Tracks, recommendedTrack{song, suggestions[i]})
		}
	}
	return batch, nil
}
func (p recProfile) excludes(id recIdentity) bool {
	return p.owned.contains(id, false) || p.recent.contains(id, true)
}
func (p recProfile) balance(tracks []recommendedTrack, count int) []recommendedTrack {
	if count <= 0 {
		return nil
	}
	var familiar, discovery []recommendedTrack
	seen := map[recIdentity]bool{}
	for _, t := range tracks {
		id := recID(t.Name, t.Artist)
		if seen[id] || p.excludes(id) {
			continue
		}
		seen[id] = true
		if p.known[id.artist] {
			familiar = append(familiar, t)
		} else {
			discovery = append(discovery, t)
		}
	}
	slices.SortStableFunc(familiar, func(a, b recommendedTrack) int {
		x, y := p.weights[recName(a.Artist)], p.weights[recName(b.Artist)]
		if x > y {
			return -1
		}
		if x < y {
			return 1
		}
		return 0
	})
	// 先分配七成熟悉歌手、三成新歌手，再补齐空位。补齐时仍遵守歌手上限。
	used := map[string]int{}
	capArtist := max(1, count*15/100)
	choose := func(rows []recommendedTrack, limit int) []recommendedTrack {
		var selected []recommendedTrack
		for _, t := range rows {
			if len(selected) >= limit {
				break
			}
			key := recName(t.Artist)
			if key == "" {
				key = "unknown:" + t.Platform + ":" + t.SongID
			}
			if used[key] < capArtist {
				used[key]++
				selected = append(selected, t)
			}
		}
		return selected
	}
	fresh := count * 3 / 10
	a := choose(familiar, count-fresh)
	b := choose(discovery, count-len(a))
	if len(b) < fresh && len(a) == count-fresh {
		clear(used)
		a = choose(familiar, count-len(b))
	}
	selected := make([]recommendedTrack, 0, len(a)+len(b))
	for len(a)+len(b) > 0 {
		n := min(2, len(a))
		selected = append(selected, a[:n]...)
		a = a[n:]
		if len(b) > 0 {
			selected = append(selected, b[0])
			b = b[1:]
		}
	}
	return selected
}

func (p *recommendationPool) update(batch recommendationSnapshot, profile recProfile, downloads []recDownload) bool {
	changed := false
	for _, task := range downloads {
		if task.Status != "COMPLETED" || task.Track.Title == "" {
			continue
		}
		title, artist := task.Track.Title, task.Track.Artist
		if !slices.ContainsFunc(p.Feedback, func(f recommendationFeedback) bool { return f.Liked && f.Name == title && f.Artist == artist }) {
			p.respond(title, artist, true)
			changed = true
		}
	}
	return p.merge(batch, profile) || changed
}

func refillRecommendations(ctx context.Context) (string, error) {
	if !refillLock.TryLock() {
		return "正在补充推荐", nil
	}
	defer refillLock.Unlock()
	request, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()
	status, err := fillRecommendations(request, recCandidates)
	if errors.Is(err, context.DeadlineExceeded) {
		return "补充推荐超时，已保留现有歌曲", nil
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		return "补充推荐失败，请检查网络和推荐设置", nil
	}
	return status, err
}
func fillRecommendations(ctx context.Context, lookup recLookup) (string, error) {
	profile, downloads, err := readRecProfile(ctx)
	if err != nil {
		return "", err
	}
	save := func(batch recommendationSnapshot) (recommendationPool, error) {
		return editPool(ctx, func(p *recommendationPool) bool { return p.update(batch, profile, downloads) })
	}
	pool, err := save(recommendationSnapshot{})
	if err != nil {
		return "", err
	}
	if len(pool.Tracks) >= recommendationLimit {
		return "推荐已补齐", nil
	}
	if profile.count == 0 {
		return "曲库还没有歌曲，请先扫描本地或 WebDAV 音源", nil
	}
	var dir searchDirectory
	providers, err := dir.load(ctx)
	if err != nil {
		return "", err
	}
	var platforms []string
	for _, provider := range providers {
		platforms = append(platforms, provider.ID)
	}
	for round := 0; round < 3 && len(pool.Tracks) < recommendationLimit; round++ {
		missing := recommendationLimit - len(pool.Tracks)
		n := missing + missing/2
		current := profile.withPool(pool)
		var reply struct{ Content, Message string }
		if err := call(ctx, "/explore/recommendations-generate", map[string]string{"prompt": current.prompt(n)}, &reply); err != nil {
			return "", err
		}
		if reply.Message != "" {
			return reply.Message, nil
		}
		suggestions := parseSuggestions(reply.Content)
		suggestions = slices.DeleteFunc(suggestions, func(s suggestion) bool { return current.excludes(recID(s.Name, s.Artist)) })
		if len(suggestions) == 0 {
			return "匹配到的新歌曲暂时不足，已保留现有推荐", nil
		}
		batch, err := matchBatch(ctx, lookup, platforms, suggestions[:min(n, len(suggestions))])
		if err != nil {
			return "", err
		}
		batch.Tracks = current.balance(batch.Tracks, missing)
		profile, downloads, err = readRecProfile(ctx)
		if err != nil {
			return "", err
		}
		pool, err = save(batch)
		if err != nil {
			return "", err
		}
	}
	if len(pool.Tracks) >= recommendationLimit {
		return "推荐已补齐", nil
	}
	return "匹配到的新歌曲暂时不足，已保留现有推荐", nil
}
