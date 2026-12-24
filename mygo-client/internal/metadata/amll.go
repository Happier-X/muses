package metadata

import (
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
)

type entry struct {
	Title, Album, File string
	Artists            []string
	Duration           float64
}

func parseEntry(line string) (entry, bool) {
	var row struct {
		RawLyricFile string
		Metadata     []json.RawMessage
	}
	if json.Unmarshal([]byte(line), &row) != nil {
		return entry{}, false
	}
	e := entry{File: strings.TrimSpace(row.RawLyricFile)}
	for _, raw := range row.Metadata {
		var pair []any
		if !decode(raw, &pair) || len(pair) < 2 {
			continue
		}
		var values []string
		for _, v := range list(pair[1]) {
			if s := str(v); s != "" {
				values = append(values, s)
			}
		}
		if len(values) == 0 {
			continue
		}
		switch str(pair[0]) {
		case "musicName":
			e.Title = values[0]
		case "artists":
			e.Artists = values
		case "album":
			e.Album = values[0]
		}
	}
	return e, e.File != "" && e.Title != ""
}

type index struct {
	entries      []entry
	exact, grams map[string][]int
	short        []string
}

func newIndex() *index { return &index{exact: map[string][]int{}, grams: map[string][]int{}} }
func (idx *index) add(e entry) {
	k := normalize(e.Title)
	if k == "" {
		return
	}
	i := len(idx.entries)
	idx.entries = append(idx.entries, e)
	text := []rune(k)
	if len(text) < 3 && len(idx.exact[k]) == 0 {
		idx.short = append(idx.short, k)
	}
	idx.exact[k] = append(idx.exact[k], i)
	for j := 0; j+3 <= len(text); j++ {
		key := string(text[j : j+3])
		idx.grams[key] = append(idx.grams[key], i)
	}
}
func (idx *index) candidates(title string) []entry {
	norm := normalize(title)
	text := []rune(norm)
	seen := map[int]bool{}
	var out []entry
	add := func(ids []int) {
		for _, i := range ids {
			if !seen[i] {
				out = append(out, idx.entries[i])
				seen[i] = true
			}
		}
	}
	add(idx.exact[norm])
	if len(text) >= 3 {
		for i := 0; i+3 <= len(text); i++ {
			add(idx.grams[string(text[i:i+3])])
		}
		for _, short := range idx.short {
			if strings.Contains(norm, short) {
				add(idx.exact[short])
			}
		}
	}
	return out
}

var delimiters = regexp.MustCompile(`(?i)/|&|\b(?:feat\.?|ft\.?|featuring|x|and)\b|、|；|;`)

func tokens(artists ...string) []string {
	var parts []string
	for _, s := range artists {
		for _, piece := range delimiters.Split(s, -1) {
			if word := normalize(piece); word != "" {
				parts = append(parts, word)
			}
		}
	}
	return parts
}
func artistScore(query, candidates []string) int {
	hits := 0
	for _, q := range query {
		for _, c := range candidates {
			if related(q, c) {
				hits++
				break
			}
		}
	}
	return 25 * min(hits, 2)
}
func rank(q request, e entry) (int, bool) {
	a, b := normalize(q.Title), normalize(e.Title)
	if !related(a, b) {
		return 0, false
	}
	score := 60
	if a == b {
		score = 100
	}
	qa, ca := tokens(q.Artist), tokens(e.Artists...)
	artist := artistScore(qa, ca)
	if len(qa) > 0 && len(ca) > 0 && artist == 0 {
		return 0, false
	}
	album := 0
	x, y := normalize(q.Album), normalize(e.Album)
	if related(x, y) {
		album = 8
		if x == y {
			album = 15
		}
	}
	if a != b && artist == 0 && album == 0 {
		return 0, false
	}
	high := (a == b || artist > 0) && (q.Duration == 0 || e.Duration == 0 || math.Abs(q.Duration-e.Duration) <= 5)
	return score + artist + album, high
}
func best(q request, entries []entry) (entry, int) {
	var found, exact entry
	score, count := 0, 0
	title := normalize(q.Title)
	for _, e := range entries {
		if normalize(e.Title) == title {
			exact = e
			count++
		}
		if n, high := rank(q, e); high && n > score {
			found = e
			score = n
		}
	}
	// 歌手可能以不同语言登记。只有唯一精确同名时才允许去掉歌手重试。
	if score == 0 && count == 1 && strings.TrimSpace(q.Artist) != "" {
		q.Artist = ""
		if n, ok := rank(q, exact); ok {
			return exact, n
		}
	}
	return found, score
}

var ttmlRoot = regexp.MustCompile(`(?i)<(?:[a-z][\w.-]*:)?tt(?:\s|>)`)

type cacheKey struct{ song, title, artist, album string }
type cached struct {
	reply   object
	expires int64
}
type database struct {
	idx   *index
	ready bool
	cache map[cacheKey]cached
	order []cacheKey
}

var dbs = map[string]*database{}
var dbOrder []string
var dbLock sync.Mutex

func (r request) amll() any {
	dbLock.Lock()
	defer dbLock.Unlock()
	db := dbs[r.Session]
	if db == nil {
		if len(dbOrder) >= 4 {
			delete(dbs, dbOrder[0])
			dbOrder = dbOrder[1:]
		}
		dbOrder = append(dbOrder, r.Session)
		db = &database{cache: map[cacheKey]cached{}}
		dbs[r.Session] = db
	}
	key := cacheKey{strings.TrimSpace(r.SongID), strings.TrimSpace(r.Title), strings.TrimSpace(r.Artist), strings.TrimSpace(r.Album)}
	save := func(reply object, expires int64) object {
		if !r.Diagnosing && !(r.Bypass && expires != 0) {
			db.order = slices.DeleteFunc(db.order, func(k cacheKey) bool {
				if k.song == key.song {
					delete(db.cache, k)
					return true
				}
				return false
			})
			if len(db.order) >= 256 {
				delete(db.cache, db.order[0])
				db.order = db.order[1:]
			}
			db.order = append(db.order, key)
			db.cache[key] = cached{reply, expires}
		}
		return reply
	}
	fail := func(reason string) object { return save(object{"reason": reason}, r.Now+300000) }
	switch r.Stage {
	case "index":
		if r.Reset || db.idx == nil {
			db.idx = newIndex()
			db.ready = false
		}
		for line := range strings.SplitSeq(r.Raw, "\n") {
			if e, ok := parseEntry(line); ok {
				db.idx.add(e)
			}
		}
		db.ready = r.Last
		return object{}
	case "failed":
		return fail("NETWORK")
	case "fetched":
		if !ttmlRoot.MatchString(r.Raw) {
			return fail("PARSE")
		}
		return save(object{"ttml": r.Raw, "file": r.Value, "score": r.Score}, 0)
	}
	if key.song == "" || key.title == "" {
		return object{"reason": "NO_MATCH"}
	}
	if hit, ok := db.cache[key]; ok && !r.Diagnosing && (hit.expires == 0 || !r.Bypass && r.Now <= hit.expires) {
		return hit.reply
	}
	if !db.ready {
		return object{"index": true}
	}
	e, score := best(r, db.idx.candidates(r.Title))
	if score == 0 {
		return fail("NO_MATCH")
	}
	if e.File == "." || e.File == ".." || strings.ContainsAny(e.File, "/\\") {
		return fail("PARSE")
	}
	return object{"file": e.File, "score": score, "url": "https://cdn.jsdelivr.net/gh/amll-dev/amll-ttml-db@main/raw-lyrics/" + escape(e.File)}
}
