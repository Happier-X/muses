package metadata

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

const gdURL = "https://music-api.gdstudio.xyz/api.php?source=netease&types="

var (
	singerSeparator = regexp.MustCompile(`[/、,，&;；]+`)
	releasePattern  = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)
	picturePattern  = regexp.MustCompile(`^https?://\S+$`)
)

func compact(value string) string {
	return strings.Map(func(c rune) rune {
		if unicode.IsLetter(c) || unicode.IsDigit(c) {
			return c
		}
		return -1
	}, canonical(value))
}
func singerKey(value string) string {
	set := map[string]bool{}
	var parts []string
	for _, part := range singerSeparator.Split(value, -1) {
		if key := compact(part); key != "" && !set[key] {
			parts = append(parts, key)
			set[key] = true
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, "\n")
}
func (r request) catalogURL() string {
	if r.Source == "gd" {
		return gdURL + "search&name=" + escape(joined(r.Title, r.Artist)) + "&count=20&pages=1"
	}
	quote := func(s string) string {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(strings.TrimSpace(s)) + `"`
	}
	query := "recording:" + quote(r.Title)
	if strings.TrimSpace(r.Artist) != "" {
		query += " AND artist:" + quote(r.Artist)
	}
	return "https://musicbrainz.org/ws/2/recording/?query=" + escape(query) + "&fmt=json&limit=15"
}

type link struct{ album, picture, lyric string }

func (r request) gd(rows []any) any {
	if rows == nil {
		return nil
	}
	hits := []object{}
	var links []link
	for _, row := range rows {
		id, title := str(row, "id"), str(row, "name")
		if id == "" || title == "" || first(str(row, "source"), "netease") != "netease" {
			continue
		}
		var singers []string
		for _, item := range list(row, "artist") {
			if s, ok := scalar(item); ok && strings.TrimSpace(s) != "" {
				singers = append(singers, s)
			}
		}
		if len(singers) == 0 {
			continue
		}
		artist, album := strings.Join(singers, " / "), str(row, "album")
		h := object{"title": title, "artist": artist, "source": "GD"}
		if album != "" {
			h["album"] = album
		}
		hits = append(hits, h)
		if strings.TrimSpace(r.Artist) != "" && compact(title) == compact(r.Title) && singerKey(artist) == singerKey(r.Artist) {
			links = append(links, link{compact(album), str(row, "pic_id"), first(str(row, "lyric_id"), id)})
		}
	}
	prioritize(links, compact(r.Album))
	covers, lyrics := []string{}, []string{}
	for _, l := range links {
		if l.picture != "" {
			covers = append(covers, gdURL+"pic&id="+escape(l.picture)+"&size=500")
		}
		lyrics = append(lyrics, gdURL+"lyric&id="+escape(l.lyric))
	}
	return object{"hits": hits, "covers": covers, "lyrics": lyrics}
}
func prioritize(links []link, album string) {
	if album != "" {
		sort.SliceStable(links, func(i, j int) bool { return links[i].album == album && links[j].album != album })
	}
}
func (r request) brainz(rows []any) any {
	seenHits := map[string]bool{}
	if rows == nil {
		return nil
	}
	hits := []object{}
	var links []link
	query := textItem{Title: r.Title, Artist: r.Artist, Album: r.Album}
	for _, row := range rows {
		title := str(row, "title")
		if title == "" {
			continue
		}
		artist := ""
		for _, c := range list(row, "artist-credit") {
			join, _ := scalar(get(c, "joinphrase"))
			artist += first(str(c, "name"), str(c, "artist", "name")) + join
		}
		releases := []object{}
		for _, v := range list(row, "releases") {
			if rel, ok := v.(object); ok {
				releases = append(releases, rel)
				if len(releases) == 5 {
					break
				}
			}
		}
		if len(releases) == 0 {
			releases = append(releases, nil)
		}
		for _, rel := range releases {
			rid, album := str(rel, "id"), str(rel, "title")
			h := object{"title": title, "source": "MUSICBRAINZ"}
			version := str(row, "disambiguation")
			if version != "" {
				h["versionInfo"] = version
			}
			if strings.TrimSpace(artist) != "" {
				h["artist"] = artist
			}
			if album != "" {
				h["album"] = album
			}
			if rid != "" {
				h["releaseId"] = "musicbrainz:" + rid
			}
			if id := str(row, "id"); id != "" {
				key := "musicbrainz:" + id
				h["recordingId"] = key
				if rel != nil {
					key += ":" + rid
				}
				h["candidateId"] = key
			}
			duration := num(str(row, "length")) / 1000
			if duration > 0 {
				h["durationSec"] = duration
			}
			raw, _ := json.Marshal(h)
			if !seenHits[string(raw)] {
				seenHits[string(raw)] = true
				hits = append(hits, h)
			}
			item := textItem{Title: title, Artist: artist, Album: album, VersionInfo: version, DurationSec: duration}
			if strings.TrimSpace(artist) != "" && compact(title) == compact(r.Title) && compact(artist) == compact(r.Artist) && !evaluate(query, item).Review {
				links = append(links, link{album: album, picture: rid})
			}
		}
	}
	prioritize(links, r.Album)
	seen := map[string]bool{}
	covers := []string{}
	for _, l := range links {
		if seen[l.picture] {
			continue
		}
		seen[l.picture] = true
		if releasePattern.MatchString(l.picture) {
			covers = append(covers, "https://coverartarchive.org/release/"+l.picture)
		}
		if len(seen) == 3 {
			break
		}
	}
	return object{"hits": hits, "covers": covers}
}
func (r request) catalog(data []byte) any {
	if r.Stage == "url" {
		return r.catalogURL()
	}
	var input struct{ Document any }
	if !decode(data, &input) {
		return nil
	}
	root := input.Document
	switch r.Stage {
	case "lookup", "search":
		return r.catalogSearch(root)
	case "cover":
		if r.Source == "gd" {
			if s := str(root, "url"); picturePattern.MatchString(s) {
				return s
			}
			return nil
		}
		for _, img := range list(root, "images") {
			if front, _ := scalar(get(img, "front")); front == "true" {
				return secure(first(str(img, "thumbnails", "1200"), str(img, "image")))
			}
		}
	case "lyric":
		s, _ := scalar(get(root, "lyric"))
		if strings.TrimSpace(s) == "" {
			return nil
		}
		hit := object{"format": "lrc", "text": s}
		if t, _ := scalar(get(root, "tlyric")); strings.TrimSpace(t) != "" {
			hit["translationText"] = t
		}
		return hit
	}
	return nil
}

var lrcTime = regexp.MustCompile(`\[\d{1,3}:\d{2}([.:]\d+)?]`)

func lrcURL(m object) any {
	title, artist, album := str(m, "title"), str(m, "artist"), str(m, "album")
	cover := m["cover"] == true
	if title == "" || cover && artist == "" {
		return nil
	}
	path := "lyrics"
	if cover {
		path = "cover"
	}
	// 保留旧端对星号和波浪号的编码，避免已有服务按原始查询串匹配失败。
	part := func(v string) string { return strings.NewReplacer("%2A", "*", "~", "%7E").Replace(escape(v)) }
	return strings.TrimRight(val(m, "base"), "/") + "/" + path + "?title=" + part(title) + "&artist=" + part(artist) + "&album=" + part(album)
}

func catalogBudget(m object) any {
	now := longValue(m["now"])
	times := list(m, "times")
	for len(times) > 0 && longValue(times[0]) <= now-300000 {
		times = times[1:]
	}
	if len(times) >= 50 {
		return nil
	}
	return append(times, now)
}

// 同一个搜索结果可用于多个专辑；缓存原始目录，命中时按本次专辑重新排序。
func (r request) catalogSearch(root any) any {
	if strings.TrimSpace(r.Title) == "" {
		return object{}
	}
	url := r.catalogURL()
	cache := r.Session != "" && !(r.Source == "mb" && r.Diagnosing)
	key := object{"scope": "catalog:" + r.Source + ":" + r.Session, "id": url}
	if r.Stage == "lookup" {
		if cache {
			key["cmd"] = "peek"
			raw, _ := memo(key).(json.RawMessage)
			var entry struct {
				At       int64
				Document any
			}
			if len(raw) > 0 && decode(raw, &entry) && r.Now-entry.At < 300000 {
				root = entry.Document
			}
		}
		if root == nil {
			plan := object{"url": url}
			if r.Source == "mb" {
				plan["headers"] = brainzHeaders
			}
			return plan
		}
	}
	var result any
	if r.Source == "gd" {
		result = r.gd(list(root))
	} else {
		result = r.brainz(list(root, "recordings"))
	}
	if result != nil && cache && r.Stage == "search" {
		key["cmd"] = "put"
		key["capacity"] = 32
		key["value"] = object{"at": r.Now, "document": root}
		memo(key)
	}
	if r.Source == "mb" && result != nil {
		obj(result)["headers"] = brainzHeaders
	}
	return result
}

var brainzHeaders = map[string]string{"User-Agent": "Muses/0.9 (https://github.com/Happier-X/muses)", "Accept": "application/json"}
