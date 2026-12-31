package metadata

import (
	"bytes"
	"encoding/base64"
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

func parseEntry(line []byte) (entry, bool) {
	var row struct {
		RawLyricFile string
		Metadata     []any
	}
	if !json.Valid(line) || !decode(line, &row) {
		return entry{}, false
	}
	e := entry{File: strings.TrimSpace(row.RawLyricFile)}
	for _, field := range row.Metadata {
		pair := list(field)
		if len(pair) < 2 {
			continue
		}
		key := str(pair[0])
		if key != "musicName" && key != "album" && key != "artists" {
			continue
		}
		var values []string
		for _, item := range list(pair[1]) {
			v := str(item)
			if v == "" {
				continue
			}
			if key == "musicName" {
				e.Title = v
				break
			}
			if key == "album" {
				e.Album = v
				break
			}
			values = append(values, v)
		}
		if len(values) > 0 {
			e.Artists = values
		}
	}
	return e, e.File != "" && e.Title != ""
}

type index struct {
	entries      []entry
	exact, grams map[string][]uint32
	short        []string
}

func newIndex() *index { return &index{exact: map[string][]uint32{}, grams: map[string][]uint32{}} }
func (idx *index) add(e entry) {
	k := normalize(e.Title)
	if k == "" {
		return
	}
	i := uint32(len(idx.entries))
	idx.entries = append(idx.entries, e)
	text := []rune(k)
	if len(text) < 3 && len(idx.exact[k]) == 0 {
		idx.short = append(idx.short, k)
	}
	idx.exact[k] = append(idx.exact[k], i)
	for j := 0; j+3 <= len(text); j++ {
		key := string(text[j : j+3])
		ids := idx.grams[key]
		if len(ids) == 0 || ids[len(ids)-1] != i {
			idx.grams[key] = append(ids, i)
		}
	}
}
func (idx *index) candidates(title string) []entry {
	norm := normalize(title)
	text := []rune(norm)
	seen := map[uint32]bool{}
	var out []entry
	add := func(ids []uint32) {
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
	idx     *index
	loading *indexBuilder
	bytes   int
	cache   map[cacheKey]cached
	order   []cacheKey
}

var dbs = map[string]*database{}
var dbOrder []string
var dbLock sync.Mutex

func amllDatabase(session string) *database {
	db := dbs[session]
	if db == nil {
		if len(dbOrder) >= 4 {
			delete(dbs, dbOrder[0])
			dbOrder = slices.Delete(dbOrder, 0, 1)
		}
		dbOrder = append(dbOrder, session)
		db = &database{cache: map[cacheKey]cached{}}
		dbs[session] = db
	}
	return db
}

func (db *database) remove(key cacheKey) {
	db.bytes -= len(val(db.cache[key].reply, "ttml"))
	delete(db.cache, key)
}

func (db *database) save(key cacheKey, reply object, expires int64) {
	db.order = slices.DeleteFunc(db.order, func(k cacheKey) bool {
		if k.song != key.song {
			return false
		}
		db.remove(k)
		return true
	})
	n := len(val(reply, "ttml"))
	if n > lyricMemoLimit {
		return
	}
	for len(db.order) >= 256 || db.bytes+n > lyricMemoLimit {
		db.remove(db.order[0])
		db.order = slices.Delete(db.order, 0, 1)
	}
	db.bytes += n
	db.order = append(db.order, key)
	db.cache[key] = cached{reply, expires}
}

func clearAmllMemos() {
	dbLock.Lock()
	defer dbLock.Unlock()
	for _, db := range dbs {
		db.idx = nil
		db.order = nil
		db.bytes = 0
		clear(db.cache)
	}
}

const amllBase = "https://cdn.jsdelivr.net/gh/amll-dev/amll-ttml-db@main/"

// 网络分块可以截断任意 UTF-8 字符。仅保留最后一行的残片，在收到完整索引前不发布。
type indexBuilder struct {
	idx  *index
	tail []byte
}

func (b *indexBuilder) feed(data []byte, last bool) bool {
	for len(data) > 0 || last && len(b.tail) > 0 {
		part, rest, complete := bytes.Cut(data, []byte{'\n'})
		if len(part)+len(b.tail) > 16<<20 {
			return false
		}
		if !complete && !last {
			b.tail = append(b.tail, part...)
			return true
		}
		if len(b.tail) != 0 {
			part = append(b.tail, part...)
			b.tail = nil
		}
		if e, ok := parseEntry(part); ok {
			b.idx.add(e)
		}
		data = rest
	}
	return true
}

func (r request) amllIndex() bool {
	dbLock.Lock()
	defer dbLock.Unlock()
	db := amllDatabase(r.Session)
	switch r.Stage {
	case "begin":
		db.loading = &indexBuilder{idx: newIndex()}
	case "discard":
		db.loading = nil
	case "chunk":
		data, err := base64.StdEncoding.DecodeString(r.Raw)
		if err != nil || db.loading == nil || !db.loading.feed(data, false) {
			db.loading = nil
			return false
		}
	case "finish":
		loading := db.loading
		db.loading = nil
		if loading == nil || !loading.feed(nil, true) {
			return false
		}
		db.idx = loading.idx
	default:
		return false
	}
	return true
}

func (r request) amll() any {
	dbLock.Lock()
	defer dbLock.Unlock()
	db := amllDatabase(r.Session)
	key := cacheKey{strings.TrimSpace(r.SongID), strings.TrimSpace(r.Title), strings.TrimSpace(r.Artist), strings.TrimSpace(r.Album)}
	save := func(reply object, expires int64) object {
		if !r.Diagnosing && !(r.Bypass && expires != 0) {
			db.save(key, reply, expires)
		}
		return reply
	}
	fail := func(reason string) object { return save(object{"reason": reason}, r.Now+300000) }
	switch r.Stage {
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
	if db.idx == nil {
		return object{"index": true, "url": amllBase + "metadata/raw-lyrics-index.jsonl", "seconds": 20}
	}
	e, score := best(r, db.idx.candidates(r.Title))
	if score == 0 {
		return fail("NO_MATCH")
	}
	if e.File == "." || e.File == ".." || strings.ContainsAny(e.File, "/\\") {
		return fail("PARSE")
	}
	return object{"file": e.File, "score": score, "url": amllBase + "raw-lyrics/" + escape(e.File), "seconds": 12}
}
