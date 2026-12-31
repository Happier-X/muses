package metadata

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"
)

const gdURL = "https://music-api.gdstudio.xyz/api.php?source=netease&types="

// GD 的三个维度共用每五分钟 50 次的滑动窗口。只在实际请求前记账，缓存命中不占用额度。
type catalogWindow struct {
	starts      [50]int64
	next, count int
}

var catalogWindows = struct {
	sync.Mutex
	sessions map[string]*catalogWindow
}{sessions: make(map[string]*catalogWindow)}

func catalogPermit(session string, now int64) bool {
	catalogWindows.Lock()
	defer catalogWindows.Unlock()
	w := catalogWindows.sessions[session]
	if w == nil {
		for id, old := range catalogWindows.sessions {
			last := old.starts[(old.next+len(old.starts)-1)%len(old.starts)]
			if last <= now-300000 {
				delete(catalogWindows.sessions, id)
			}
		}
		w = &catalogWindow{}
		catalogWindows.sessions[session] = w
	}
	if w.count == len(w.starts) && w.starts[w.next] > now-300000 {
		return false
	}
	w.starts[w.next] = now
	w.next = (w.next + 1) % len(w.starts)
	w.count = min(w.count+1, len(w.starts))
	return true
}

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

// 缓存只保留可展示的字段和详情标识，详情按每次查询的专辑重新排序。
type catalogPage struct {
	At    int64
	Hits  []object
	Links []link
}
type link struct{ Album, Picture, Lyric string }

func (r request) gd(rows []any) *catalogPage {
	if rows == nil {
		return nil
	}
	hits := []object{}
	var links []link
	titleKey, artistKey := compact(r.Title), singerKey(r.Artist)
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
		if strings.TrimSpace(r.Artist) != "" && compact(title) == titleKey && singerKey(artist) == artistKey {
			links = append(links, link{compact(album), str(row, "pic_id"), first(str(row, "lyric_id"), id)})
		}
	}
	return &catalogPage{r.Now, hits, links}
}
func prioritize(links []link, album string) {
	if album != "" {
		sort.SliceStable(links, func(i, j int) bool { return links[i].Album == album && links[j].Album != album })
	}
}
func (r request) brainz(rows []any) *catalogPage {
	type releaseKey struct {
		title, artist, album, version, release, candidate string
		duration                                          float64
	}
	seenHits := map[releaseKey]bool{}
	if rows == nil {
		return nil
	}
	hits := []object{}
	var links []link
	query := textItem{Title: r.Title, Artist: r.Artist}
	titleKey, artistKey := compact(r.Title), compact(r.Artist)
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
			key := releaseKey{title, val(h, "artist"), album, version, rid, val(h, "candidateId"), max(0, duration)}
			if !seenHits[key] {
				seenHits[key] = true
				hits = append(hits, h)
			}
			item := textItem{Title: title, Artist: artist, Album: album, VersionInfo: version, DurationSec: duration}
			if strings.TrimSpace(artist) != "" && compact(title) == titleKey && compact(artist) == artistKey && !evaluate(query, item).Review {
				links = append(links, link{Album: album, Picture: rid})
			}
		}
	}
	return &catalogPage{r.Now, hits, links}
}

func (r request) catalogResult(page *catalogPage) object {
	if !r.Cover && r.Dimension != "lyrics" {
		return r.textHits(page.Hits)
	}
	links := page.Links
	if r.Source == "gd" {
		prioritize(links, compact(r.Album))
		var urls []string
		for _, l := range links {
			if !r.Cover {
				urls = append(urls, gdURL+"lyric&id="+escape(l.Lyric))
			} else if l.Picture != "" {
				urls = append(urls, gdURL+"pic&id="+escape(l.Picture)+"&size=500")
			}
		}
		if len(urls) == 0 {
			return object{}
		}
		return object{"details": urls}
	}
	prioritize(links, r.Album)
	seen := map[string]bool{}
	covers := []string{}
	for _, l := range links {
		if seen[l.Picture] {
			continue
		}
		seen[l.Picture] = true
		if releasePattern.MatchString(l.Picture) {
			covers = append(covers, "https://coverartarchive.org/release/"+l.Picture)
		}
		if len(seen) == 3 {
			break
		}
	}
	return object{"details": covers, "headers": brainzHeaders, "optional": true}
}

// 用字符串直接解码并拒绝尾随内容。保留数字原文，避免长编号丢失精度。
func decodeCatalog(raw string, dst any) bool {
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	return d.Decode(dst) == nil && strings.TrimSpace(raw[d.InputOffset():]) == ""
}

func (r request) scrape() any {
	r.Cover = r.Dimension == "cover"
	r.Candidates = r.Dimension == "candidates"
	if r.Source == "gd" || r.Source == "mb" {
		if (r.Cover || r.Dimension == "lyrics") && strings.TrimSpace(r.Artist) == "" {
			return object{}
		}
		var root any
		if r.Stage == "search" && !decodeCatalog(r.Raw, &root) {
			return nil
		}
		return r.catalogSearch(root)
	}
	if r.Stage == "lookup" {
		if plan := r.plan(); plan != nil {
			return plan
		}
		return object{}
	}
	return r.parse()
}

func (r request) scrapeDetail() any {
	if r.Source != "gd" && r.Source != "mb" {
		if pic := r.detail(); pic != "" {
			return object{"cover": pic}
		}
		return object{}
	}
	var root object
	if !decodeCatalog(r.Raw, &root) || root == nil {
		return nil
	}
	if r.Dimension == "lyrics" {
		s, _ := scalar(get(root, "lyric"))
		if strings.TrimSpace(s) == "" {
			return object{}
		}
		hit := object{"format": "lrc", "text": s}
		if t, _ := scalar(get(root, "tlyric")); strings.TrimSpace(t) != "" {
			hit["translationText"] = t
		}
		return object{"lyric": hit}
	}
	if r.Source == "gd" {
		if url := str(root, "url"); picturePattern.MatchString(url) {
			return object{"cover": url}
		}
	} else {
		for _, img := range list(root, "images") {
			if front, _ := scalar(get(img, "front")); front == "true" {
				if url := secure(first(str(img, "thumbnails", "1200"), str(img, "image"))); url != "" {
					return object{"cover": url}
				}
				break
			}
		}
	}
	return object{}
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

func (r request) catalogSearch(root any) any {
	if strings.TrimSpace(r.Title) == "" {
		return object{}
	}
	url := r.catalogURL()
	cache := r.Session != "" && !(r.Source == "mb" && r.Diagnosing)
	// GD 把标题和歌手拼到同一个查询参数，区分边界以免把不同歌曲的详情混用。
	key := object{"scope": "catalog:" + r.Source + ":" + r.Session, "id": url + "\x00" + strings.TrimSpace(r.Title)}
	if r.Stage == "lookup" {
		if cache {
			key["cmd"] = "peek"
			raw, _ := memo(key).(json.RawMessage)
			var page catalogPage
			if len(raw) > 0 && decode(raw, &page) && r.Now >= page.At && r.Now-page.At < 300000 {
				return r.catalogResult(&page)
			}
		}
		plan := object{"url": url}
		if r.Source == "mb" {
			plan["headers"] = brainzHeaders
		}
		return plan
	}
	var page *catalogPage
	if r.Source == "gd" {
		page = r.gd(list(root))
	} else {
		page = r.brainz(list(root, "recordings"))
	}
	if page == nil {
		return nil
	}
	if cache && r.Stage == "search" {
		key["cmd"] = "put"
		key["capacity"] = 32
		key["value"] = page
		memo(key)
	}
	return r.catalogResult(page)
}

var brainzHeaders = map[string]string{"User-Agent": "Muses/0.9 (https://github.com/Happier-X/muses)", "Accept": "application/json"}
