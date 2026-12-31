package metadata

import (
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"
)

var labels = []string{"现场版", "混音版", "重制版", "不插电版", "伴奏版", "样带版"}
var versions = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(?:^|[^a-z])live(?:$|[^a-z])|现场版?|演唱会`),
	regexp.MustCompile(`(?i)(?:^|[^a-z])remix(?:$|[^a-z])|混音版?`),
	regexp.MustCompile(`(?i)(?:^|[^a-z])remaster(?:ed)?(?:$|[^a-z])|重制版?|重新母带`),
	regexp.MustCompile(`(?i)(?:^|[^a-z])(?:acoustic|unplugged)(?:$|[^a-z])|不插电版?`),
	regexp.MustCompile(`(?i)(?:^|[^a-z])(?:instrumental|karaoke|off\s*vocal)(?:$|[^a-z])|伴奏版?|纯音乐版?`),
	regexp.MustCompile(`(?i)(?:^|[^a-z])demo(?:$|[^a-z])|样带版?`),
}
var brackets = regexp.MustCompile(`\([^()]*\)|\[[^\[\]]*\]|【[^【】]*】`)
var tail = regexp.MustCompile(`\s[-–—:]\s*(.+)$`)
var cnTail = regexp.MustCompile(`(?:现场版|演唱会版|混音版|重制版|不插电版|伴奏版|纯音乐版|样带版)$`)
var year = regexp.MustCompile(`\b\d{4}\b`)
var label = regexp.MustCompile(`(?i)\b(?:version|ver)\b\.?|版本|版`)
var location = regexp.MustCompile(`(?i)^(?:at|from|in)\b`)
var punctuation = regexp.MustCompile(`[^\p{L}\p{N}]+`)

func canonical(s string) string { return strings.ToLower(strings.TrimSpace(norm.NFKC.String(s))) }
func words(s string) string {
	return strings.TrimSpace(punctuation.ReplaceAllString(canonical(s), " "))
}

type profile struct {
	base          string
	flags         int
	years, places []string
}

func collect(dst *[]string, v string) {
	if !slices.Contains(*dst, v) {
		*dst = append(*dst, v)
		slices.Sort(*dst)
	}
}
func (p *profile) note(s string) bool {
	s = strings.TrimSpace(strings.Trim(s, "()[]【】"))
	rest := s
	flags := 0
	for i, re := range versions {
		if re.MatchString(s) {
			flags |= 1 << i
			rest = re.ReplaceAllString(rest, " ")
		}
	}
	if flags == 0 {
		return false
	}
	rest = strings.TrimSpace(label.ReplaceAllString(year.ReplaceAllString(rest, " "), " "))
	if flags&1 != 0 && location.MatchString(rest) && location.ReplaceAllString(rest, "") != "" {
		collect(&p.places, words(location.ReplaceAllString(rest, "")))
	} else if words(rest) != "" {
		return false
	}
	for _, v := range year.FindAllString(s, -1) {
		collect(&p.years, v)
	}
	p.flags |= flags
	return true
}
func describe(s string) profile {
	var p profile
	base := strings.TrimSpace(brackets.ReplaceAllStringFunc(norm.NFKC.String(s), func(m string) string {
		if p.note(m) {
			return " "
		}
		return m
	}))
	if m := tail.FindStringSubmatchIndex(base); m != nil && p.note(base[m[2]:]) {
		base = strings.TrimSpace(base[:m[0]])
	}
	if m := cnTail.FindStringIndex(base); m != nil {
		p.note(base[m[0]:])
		base = base[:m[0]]
	}
	p.base = words(base)
	return p
}
func (p profile) names() string {
	var a []string
	for i, v := range labels {
		if p.flags&(1<<i) != 0 {
			a = append(a, v)
		}
	}
	return strings.Join(a, "、")
}

type evidence struct {
	Score    int      `json:"score"`
	Reasons  []string `json:"reasons"`
	Warnings []string `json:"warnings"`
	Review   bool     `json:"requiresReview"`
	Release  *int     `json:"releaseScore"`
	Complete int      `json:"completeness"`
}

func (e *evidence) warn(s string) { e.Warnings = append(e.Warnings, s); e.Review = true }
func (e *evidence) compare(name, a, b string, weight int) *int {
	if a == "" || b == "" {
		return nil
	}
	n := 0
	if a == b {
		n = 100
		e.Reasons = append(e.Reasons, name+"一致")
	} else if related(a, b) {
		n = 50
		e.Reasons = append(e.Reasons, name+"相近")
		if weight != 0 {
			e.warn(name + "仅相近，请核对")
		}
	} else {
		e.Warnings = append(e.Warnings, name+"不同")
		if weight != 0 {
			e.Review = true
		}
	}
	e.Score += weight * n / 100
	return &n
}
func (e *evidence) details(name string, a, b []string) {
	if slices.Equal(a, b) {
		return
	}
	if len(a)*len(b) == 0 {
		e.warn(name + "信息不完整，请核对")
		e.Score -= 3
	} else {
		e.warn(name + "不同")
		e.Score -= 5
	}
}

type textItem struct {
	Title, Artist, Album, Path, VersionInfo, Source, RecordingID, ReleaseID, CandidateID string
	DurationSec                                                                          float64
	UserEditedFields                                                                     []string
	MetaSources                                                                          struct{ Title string }
}

func evaluate(q, h textItem) evidence {
	a, b := describe(q.Title), describe(h.Title)
	e := evidence{Reasons: []string{}, Warnings: []string{}}
	if v := strings.TrimSpace(h.VersionInfo); v != "" && !b.note(norm.NFKC.String(v)) {
		text := []rune(v)
		e.warn("候选有额外录音说明，请核对：" + string(text[:min(len(text), 120)]))
	}
	e.compare("标题主体", a.base, b.base, 50)
	e.compare("歌手", words(q.Artist), words(h.Artist), 30)
	e.Release = e.compare("专辑", words(q.Album), words(h.Album), 0)
	bonus := 10
	switch {
	case a.flags == b.flags:
		if a.flags != 0 {
			e.Reasons = append(e.Reasons, "版本标记一致（"+b.names()+"）")
		}
	case a.flags == 0:
		e.warn("候选为" + b.names() + "，搜索词未标明版本")
		bonus -= 4
	case b.flags == 0:
		e.warn("搜索词为" + a.names() + "，候选未标明版本")
		bonus -= 4
	default:
		e.warn("版本标记不同：搜索词为" + a.names() + "，候选为" + b.names())
		bonus -= 8
	}
	if strings.TrimSpace(q.Title) != "" && strings.TrimSpace(h.Title) != "" {
		e.Score += bonus
	}
	e.details("版本年份", a.years, b.years)
	e.details("现场地点", a.places, b.places)
	if x, y := q.DurationSec, h.DurationSec; x > 0 && y > 0 {
		diff := math.Abs(x - y)
		if diff <= max(3, min(5, min(x, y)*0.02)) {
			e.Score += 10
			e.Reasons = append(e.Reasons, "时长接近")
		} else {
			e.warn("时长不同（相差" + strconv.Itoa(int(math.RoundToEven(diff))) + "秒）")
		}
	}
	e.Score = max(0, min(100, e.Score))
	for _, s := range []string{h.Title, h.Artist, h.Album} {
		if strings.TrimSpace(s) != "" {
			e.Complete++
		}
	}
	return e
}
func (q textItem) weak() bool {
	path := strings.TrimRight(strings.TrimSpace(q.Path), "/\\")
	file := path[strings.LastIndexAny(path, "/\\")+1:]
	if i := strings.LastIndexByte(file, '.'); i > 0 {
		file = file[:i]
	}
	return strings.TrimSpace(file) != "" && strings.TrimSpace(q.Title) != "" && normalize(q.Title) == normalize(file)
}
func (q textItem) fill(h textItem, stage string) any {
	blank := func(v string) bool { return strings.TrimSpace(v) == "" }
	open := func(k string) bool { return !slices.Contains(q.UserEditedFields, k) }
	title := open("title") && q.weak()
	artist, album := open("artist") && blank(q.Artist), open("album") && blank(q.Album)
	if stage == "need" {
		return artist || album || title && (q.MetaSources.Title != "CLOUD" || q.DurationSec != 0 && !blank(q.Artist))
	}
	updates := object{}
	if title && related(normalize(q.Title), normalize(h.Title)) {
		updates["title"] = strings.TrimSpace(h.Title)
	}
	if artist && !blank(h.Artist) {
		updates["artist"] = strings.TrimSpace(h.Artist)
	}
	if album && !blank(h.Album) {
		updates["album"] = strings.TrimSpace(h.Album)
	}
	if stage == "fills" {
		return len(updates) > 0
	}
	return updates
}

// 自动匹配和独立的候选选择共用评分，平分时保留最先出现的结果。
func (r request) hitScore(title, artist, album string) int {
	n := r.score(track{title: title, artist: artist, album: album})
	if strings.TrimSpace(artist) != "" {
		n++
	}
	if strings.TrimSpace(album) != "" {
		n++
	}
	return n
}

func (r request) textHits(hits []object) object {
	if !r.Candidates && len(hits) > 1 {
		best, score := 0, -1
		for i, h := range hits {
			if n := r.hitScore(val(h, "title"), val(h, "artist"), val(h, "album")); n > score {
				best, score = i, n
			}
		}
		hits = hits[best : best+1]
	}
	return object{"hits": hits}
}

func textMatch(data []byte, r request) any {
	var input struct {
		Query, Hit textItem
		Scope      string
		Now        json.Number
		ID         string
		Hits       []textItem
		Max        int
	}
	if json.Unmarshal(data, &input) != nil {
		return nil
	}
	q, h := input.Query, input.Hit
	switch r.Stage {
	case "cacheKey":
		return q.cacheKey()
	case "prepare":
		if strings.TrimSpace(q.Title) == "" {
			return object{"failure": "NO_MATCH"}
		}
		if !r.Cover && q.fill(textItem{}, "need") != true {
			return object{"failure": "NOT_NEEDED"}
		}
		key := q.cacheKey()
		if input.Scope != "" && negativeCache(object{"cmd": "blocked", "scope": input.Scope, "id": input.ID, "now": input.Now, "query": key}) == true {
			return object{"failure": "NO_MATCH"}
		}
		return object{"key": key}
	case "accept":
		if q.fill(h, "fills") != true {
			return nil
		}
		if q.confident(h) {
			return "HIGH"
		}
		return "LOW"
	case "keyword":
		var parts []string
		for _, part := range []string{q.Title, q.Artist, q.Album} {
			if strings.TrimSpace(part) != "" {
				parts = append(parts, part)
			}
		}
		return strings.TrimSpace(strings.Join(parts, " "))
	case "weak":
		return q.weak()
	case "related":
		return related(normalize(q.Title), normalize(h.Title))
	case "confidence":
		return q.confident(h)
	case "need", "fills", "merge":
		return q.fill(h, r.Stage)
	case "evidence":
		return evaluate(q, h)
	case "pick":
		best, score := -1, -1
		query := request{Title: q.Title, Artist: q.Artist, Album: q.Album}
		for i, v := range input.Hits {
			n := query.hitScore(v.Title, v.Artist, v.Album)
			if n > score {
				score = n
				best = i
			}
		}
		return best
	case "rank":
		return rankTextIndices(q, input.Hits, input.Max)
	}
	return nil
}

func rankTextIndices(q textItem, hits []textItem, limit int) []int {
	seen := map[[9]string]bool{}
	ids := []int{}
	scores := make([]evidence, len(hits))
	for i, item := range hits {
		key := [9]string{canonical(item.Title), canonical(item.Artist), canonical(item.Album), item.Source, item.RecordingID, item.ReleaseID, item.CandidateID, item.VersionInfo, strconv.FormatFloat(max(0, item.DurationSec), 'g', -1, 64)}
		if seen[key] {
			continue
		}
		seen[key] = true
		scores[i] = evaluate(q, item)
		ids = append(ids, i)
	}
	release := func(e evidence) int {
		if e.Release == nil {
			return -1
		}
		return *e.Release
	}
	slices.SortStableFunc(ids, func(i, j int) int {
		a, b := scores[i], scores[j]
		if a.Review != b.Review {
			if a.Review {
				return 1
			}
			return -1
		}
		if a.Score != b.Score {
			return b.Score - a.Score
		}
		if release(a) != release(b) {
			return release(b) - release(a)
		}
		return b.Complete - a.Complete
	})
	return ids[:min(max(0, limit), len(ids))]
}

func (q textItem) confident(h textItem) bool {
	a, b := normalize(q.Title), normalize(h.Title)
	x, y := normalize(q.Artist), normalize(h.Artist)
	return related(a, b) && (related(x, y) || a == b && x == "")
}
func (q textItem) cacheKey() string {
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode([]string{strings.TrimSpace(q.Title), strings.TrimSpace(q.Artist), strings.TrimSpace(q.Album)})
	return strings.TrimSpace(buf.String())
}
