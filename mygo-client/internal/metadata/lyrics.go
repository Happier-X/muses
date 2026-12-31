package metadata

import (
	"encoding/base64"
	"fmt"
	"maps"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

func identity(s string) string {
	return strings.Map(func(c rune) rune {
		if unicode.IsLetter(c) || unicode.IsDigit(c) {
			return unicode.ToLower(c)
		}
		return -1
	}, s)
}

var separators = regexp.MustCompile(`[/、,，&;；]+`)

func names(s string) map[string]bool {
	m := map[string]bool{}
	for _, a := range separators.Split(s, -1) {
		if k := identity(a); k != "" {
			m[k] = true
		}
	}
	return m
}
func (r request) lyricScore(t track) int {
	if identity(t.title) == "" || identity(t.title) != identity(r.Title) {
		return -1
	}
	if r.Duration > 0 && t.duration > 0 && math.Abs(r.Duration-t.duration) > 10 {
		return -1
	}
	if strings.TrimSpace(r.Artist) != "" && !maps.Equal(names(t.artist), names(r.Artist)) {
		return -1
	}
	score := 0
	if related(t.title, strings.TrimSpace(r.Title)) {
		score += 10
	}
	if related(t.artist, strings.TrimSpace(r.Artist)) {
		score += 6
	}
	if related(t.album, strings.TrimSpace(r.Album)) {
		score += 3
	}
	return score
}

var kgHeaders = map[string]string{"User-Agent": "KuGou2012-9020-ExpandSearchManager", "KG-RC": "1", "KG-THash": "expand_search_manager.cpp:852736169:451"}
var kwHeaders = map[string]string{"User-Agent": "Mozilla/5.0", "Accept": "application/json,text/plain,*/*", "Referer": "https://www.kuwo.cn/"}
var hasTime = regexp.MustCompile(`\[\d+:\d+`)
var syncedTime = regexp.MustCompile(`\[\d{1,2}:\d{2}`)

func timed(text string) object {
	if !hasTime.MatchString(text) {
		return object{}
	}
	return object{"text": text}
}
func next(stage, path string, h any) object { return object{"stage": stage, "url": path, "headers": h} }
func kgSearch(keyword, id string, duration float64) object {
	return next("candidate", "http://lyrics.kugou.com/search?ver=1&man=yes&client=pc&keyword="+url.QueryEscape(keyword)+"&hash="+url.QueryEscape(id)+"&timelength="+strconv.FormatInt(int64(duration*1000), 10)+"&lrctxt=1", kgHeaders)
}
func kwID(id string) string {
	if strings.HasPrefix(strings.ToUpper(id), "MUSIC_") {
		return id[6:]
	}
	return id
}
func kwSearch(id string) object {
	return next("rows", "https://www.kuwo.cn/openapi/v1/www/lyric/getlyric?musicId="+url.QueryEscape(id), kwHeaders)
}

// 平台字段只在原曲来源相同时使用，保留超出浮点精度的歌曲编号。
func (r *request) resolveTrack() {
	if r.Ref == nil || r.Ref.Platform != r.Source {
		return
	}
	var info object
	if !decode([]byte(r.Ref.MusicInfoJson), &info) {
		return
	}
	field := func(keys ...string) string {
		for _, key := range keys {
			if v := val(info, key); strings.TrimSpace(v) != "" && v != "null" {
				return v
			}
		}
		return ""
	}
	numeric := func(v string) string {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return ""
		}
		return strconv.FormatInt(id, 10)
	}
	switch r.Source {
	case "kw":
		r.Value = field("songmid", "songId", "id")
	case "wy":
		r.Value = numeric(field("songmid", "songId", "id"))
	case "tx":
		r.Value = field("songmid", "mid", "id")
		r.SongID = numeric(field("songid", "songId"))
	case "kg":
		r.Value = field("hash", "songmid", "id")
	case "mg":
		r.Value = field("copyrightId", "songmid", "id")
	}
}

func (r request) lyrics() object {
	if r.Stage == "" {
		r.resolveTrack()
	}

	var raw any
	invalid := r.Stage != "" && r.Stage != "plain" && r.Stage != "txBody" && !decodeCatalog(r.Raw, &raw)
	if invalid {
		raw = nil
	}
	if r.Source == "wy" || r.Source == "tx" {
		step := r.platform(raw)
		if invalid && (r.Stage == "wyBody" || r.Stage == "txWords") {
			step["invalid"] = true
		}
		return step
	}
	if r.Source == "lrclib" {
		return r.lrclib(raw)
	}
	keyword := joined(r.Title, r.Artist, r.Album)
	switch r.Stage {
	case "":
		if r.Source == "kg" && r.Value != "" {
			return kgSearch(keyword, r.Value, r.Duration)
		}
		if r.Source == "kw" && kwID(r.Value) != "" {
			return kwSearch(kwID(r.Value))
		}
		if keyword == "" {
			return object{}
		}
		p, ok := r.plan().(object)
		if !ok {
			return object{}
		}
		p["stage"] = "tracks"
		if r.Source == "mg" && r.Value != "" {
			p["value"] = r.Value
		}
		if r.Source == "kw" {
			p["headers"] = kwHeaders
		}
		return p
	case "tracks":
		var selected any
		var item track
		score := -1
		for _, row := range compatibleRows(raw, paths[r.Source]...) {
			t := r.track(row)
			if r.Source == "mg" && r.Value != "" {
				if str(row, "copyrightId") == r.Value {
					selected = row
					break
				}
				continue
			}
			if r.Source == "kw" {
				t.duration = 0
				t.id = kwID(t.id)
			}
			if r.Source != "mg" && t.id == "" {
				continue
			}
			if n := r.lyricScore(t); n > score {
				score = n
				item = t
				selected = row
			}
		}
		if selected == nil {
			return object{}
		}
		switch r.Source {
		case "kg":
			return kgSearch(first(str(selected, "FileName"), item.title, keyword), item.id, max(0, item.duration))
		case "kw":
			return kwSearch(item.id)
		case "mg":
			if text := str(selected, "lyrics"); hasTime.MatchString(text) {
				return timed(text)
			}
			if path := str(selected, "lrcUrl"); path != "" {
				return next("plain", path, r.plan().(object)["headers"])
			}
		}
	case "plain":
		return timed(strings.TrimSpace(r.Raw))
	case "candidate":
		if a := compatibleRows(raw, "candidates"); len(a) > 0 {
			id, key := str(a[0], "id"), str(a[0], "accesskey")
			if id != "" && key != "" {
				return next("content", "http://lyrics.kugou.com/download?ver=1&client=pc&id="+url.QueryEscape(id)+"&accesskey="+url.QueryEscape(key)+"&fmt=lrc&charset=utf8", kgHeaders)
			}
		}
	case "content":
		text := str(raw, "content")
		if !strings.Contains(text, "[") {
			decoded, err := base64.StdEncoding.DecodeString(text)
			if err != nil {
				decoded, _ = base64.RawStdEncoding.DecodeString(text)
			}
			text = string(decoded)
		}
		return timed(text)
	case "rows":
		return kwRows(compatibleRows(raw, "data", "lrclist"))
	}
	return object{}
}

var latin = regexp.MustCompile("[A-Za-z]")
var han = regexp.MustCompile("[㐀-鿿]")

type row struct {
	time float64
	text string
}

func lines(rows []row) string {
	var out []string
	for _, r := range rows {
		if math.IsNaN(r.time) {
			continue
		}
		ms := int64(max(0, r.time) * 1000)
		out = append(out, fmt.Sprintf("[%02d:%02d.%03d]%s", ms/60000, ms/1000%60, ms%1000, r.text))
	}
	return strings.Join(out, "\n")
}
func kwRows(raw []any) object {
	var rows []row
	marker := -1
	for _, item := range raw {
		text := str(item, "lineLyric")
		if text == "" {
			continue
		}
		if marker < 0 && strings.Contains(text, "以下歌词翻译") {
			marker = len(rows)
		}
		t, err := strconv.ParseFloat(str(item, "time"), 64)
		if err != nil || math.IsInf(t, 0) {
			t = math.NaN()
		}
		rows = append(rows, row{t, text})
	}
	pair := func(i int) bool {
		return latin.MatchString(rows[i].text) && !han.MatchString(rows[i].text) && han.MatchString(rows[i+1].text)
	}
	start := marker + 1
	if marker < 0 {
		start = len(rows)
		for i := 0; i+1 < len(rows); i++ {
			if rows[i].time > 0 && pair(i) {
				start = i
				break
			}
		}
	}
	paired := len(rows)-start >= 6 && (len(rows)-start)%2 == 0
	var original, translations []row
	for i := start; paired && i < len(rows); i += 2 {
		a, b := rows[i], rows[i+1]
		paired = pair(i) && b.time >= a.time && (b.time == a.time || i+2 == len(rows) || math.IsNaN(rows[i+2].time) || b.time == rows[i+2].time)
		original = append(original, a)
		translations = append(translations, row{a.time, b.text})
	}
	if !paired {
		return timed(lines(rows))
	}
	if marker >= 0 {
		start = marker
	}
	return object{"text": lines(append(rows[:start], original...)), "translation": lines(translations)}
}

var lrcHeaders = map[string]string{"User-Agent": "Muses/0.1.2 (local music player; https://github.com/Happier-X/muses)", "Accept": "application/json"}

func synced(row any) string {
	if get(row, "instrumental") == true || str(row, "instrumental") == "true" {
		return ""
	}
	if s := str(row, "syncedLyrics"); syncedTime.MatchString(s) {
		return s
	}
	return ""
}
func (r request) lrclib(raw any) object {
	title := strings.TrimSpace(r.Title)
	if title == "" {
		return object{}
	}
	p := "track_name=" + url.QueryEscape(title)
	if s := strings.TrimSpace(r.Artist); s != "" {
		p += "&artist_name=" + url.QueryEscape(s)
	}
	if s := strings.TrimSpace(r.Album); s != "" {
		p += "&album_name=" + url.QueryEscape(s)
	}
	switch r.Stage {
	case "":
		if r.Duration > 0 {
			p += fmt.Sprintf("&duration=%d", int64(math.Round(r.Duration)))
		}
		return next("exact", "https://lrclib.net/api/get?"+p, lrcHeaders)
	case "exact":
		if text := synced(raw); text != "" {
			return timed(text)
		}
		return next("fallback", "https://lrclib.net/api/search?"+p, lrcHeaders)
	}
	bestScore, delta := -1, math.Inf(1)
	var best, closest string
	for _, row := range list(raw) {
		text := synced(row)
		if text == "" {
			continue
		}
		t := track{title: first(str(row, "trackName"), str(row, "name")), artist: str(row, "artistName"), album: str(row, "albumName"), duration: num(str(row, "duration"))}
		score := r.lyricScore(t)
		if score < 0 {
			continue
		}
		if score > bestScore {
			bestScore = score
			best = text
		}
		if diff := math.Abs(t.duration - r.Duration); r.Duration > 0 && t.duration > 0 && diff <= 3 && diff < delta {
			delta = diff
			closest = text
		}
	}
	return timed(first(closest, best))
}
