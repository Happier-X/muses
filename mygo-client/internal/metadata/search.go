// Package metadata 统一处理在线曲目、封面和歌词候选。
package metadata

import (
	"bytes"
	"encoding/json"
	"math"
	"muses/mygo-client/internal/contract"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"
)

type object = map[string]any
type request struct {
	Ref                                                   *contract.OnlineTrackRef
	Session, SongID, Stage                                string
	Duration                                              float64
	Now                                                   int64
	Score                                                 int
	Bypass, Diagnosing, Last, Reset                       bool
	Action, Source, Title, Artist, Album, Raw, Value, Hex string
	Cover, Candidates                                     bool
}

func decode(data []byte, dst any) bool {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	return d.Decode(dst) == nil
}
func get(v any, path ...string) any {
	for _, k := range path {
		m, _ := v.(object)
		v = m[k]
	}
	return v
}
func list(v any, path ...string) []any { a, _ := get(v, path...).([]any); return a }
func str(v any, path ...string) string {
	switch x := get(v, path...).(type) {
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return x.String()
	}
	return ""
}
func first(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
func num(s string) float64 {
	n, _ := strconv.ParseFloat(s, 64)
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0
	}
	return n
}
func joined(parts ...string) string {
	var a []string
	for _, v := range parts {
		if t := strings.TrimSpace(v); t != "" {
			a = append(a, t)
		}
	}
	return strings.Join(a, " ")
}

var decor = regexp.MustCompile(`[「」『』【】\[\]()（）{}<>《》"']`)
var suffix = regexp.MustCompile(`\b(live|remix|remaster(?:ed)?|ver\.?|version|acoustic|instrumental|off\s*vocal|karaoke|edit|mix)\b`)
var punct = regexp.MustCompile(`[-–—_:|/\\·•~,，.。!！?？+]+`)

func normalize(s string) string {
	s = strings.ToLower(norm.NFKC.String(s))
	s = decor.ReplaceAllString(s, " ")
	s = suffix.ReplaceAllString(s, " ")
	return strings.Join(strings.Fields(punct.ReplaceAllString(s, " ")), " ")
}
func related(a, b string) bool {
	return a != "" && b != "" && (strings.Contains(a, b) || strings.Contains(b, a))
}
func escape(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

func (r request) plan() any {
	album := r.Album
	if r.Candidates || r.Source == "itunes" && !r.Cover {
		album = ""
	}
	q := escape(joined(r.Title, r.Artist, album))
	if q == "" || r.Source == "itunes" && !r.Cover && strings.TrimSpace(r.Title) == "" {
		return nil
	}
	var path, ref string
	h := map[string]string{"User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:120.0) Gecko/20100101 Firefox/120.0", "Accept": "application/json,text/plain,*/*"}
	switch r.Source {
	case "wy":
		path = "https://music.163.com/api/search/get/web?s=" + q + "&type=1&offset=0&total=true&limit=10"
		ref = "https://music.163.com/"
	case "kw":
		path = "https://search.kuwo.cn/r.s?client=kt&all=" + q + "&pn=0&rn=10&uid=794762570&ver=kwplayer_ar_9.2.2.1&vipver=1&show_copyright_off=1&newver=1&ft=music&cluster=0&strategy=2012&encoding=utf8&rformat=json&vermerge=1&mobi=1&issubtitle=1"
		h["User-Agent"] = "Mozilla/5.0"
	case "kg":
		path = "https://songsearch.kugou.com/song_search_v2?keyword=" + q + "&page=1&pagesize=10&userid=0&clientver=&platform=WebFilter&filter=2&iscorrection=1&privilege_filter=0&area_code=1"
		ref = "https://www.kugou.com/"
	case "mg":
		path = "https://m.music.migu.cn/migu/remoting/scr_search_tag?rows=10&type=2&keyword=" + q + "&pgc=1"
		ref = "https://m.music.migu.cn/"
	case "tx":
		path = "https://c.y.qq.com/soso/fcgi-bin/search_for_qq_cp?g_tk=5381&uin=0&format=json&inCharset=utf-8&outCharset=utf-8&notice=0&platform=h5&needNewCode=1&w=" + q + "&zhidaqu=1&catZhida=1&t=0&flag=1&ie=utf-8&sem=1&aggr=0&perpage=10&n=10&p=1&remoteplace=txt.mqq.all"
		ref = "https://y.qq.com/"
	case "itunes":
		limit := "20"
		h = map[string]string{}
		if r.Cover {
			limit = "5"
			h["Accept"] = "application/json"
		}
		path = "https://itunes.apple.com/search?term=" + q + "&entity=song&limit=" + limit
	default:
		return nil
	}
	if ref != "" {
		h["Referer"] = ref
	}
	plan := object{"url": path, "headers": h}
	if r.Cover {
		if r.Source == "kw" {
			plan["detailHeaders"] = object{"Accept": "text/plain,*/*"}
		}
		if r.Source == "wy" {
			plan["skipDetailErrors"] = true
		}
	}
	return plan
}

type track struct {
	title, artist, album, id, release, pic string
	duration                               float64
}

func (r request) score(t track) int {
	total := 0
	if related(normalize(t.title), normalize(r.Title)) {
		total += 10
	}
	if related(normalize(t.artist), normalize(r.Artist)) {
		total += 6
	}
	if related(normalize(t.album), normalize(r.Album)) {
		total += 3
	}
	return total
}
func artists(v any, key string) string {
	var names []string
	for _, item := range list(v, key) {
		names = append(names, str(item, "name"))
	}
	return joined(names...)
}
func (r request) track(row any) track {
	v := func(k string) string { return str(row, k) }
	switch r.Source {
	case "wy":
		return track{title: v("name"), artist: artists(row, "artists"), album: str(row, "album", "name"), id: v("id"), duration: num(v("duration")) / 1000}
	case "kw":
		return track{title: v("SONGNAME"), artist: v("ARTIST"), album: v("ALBUM"), id: v("MUSICRID"), duration: num(v("DURATION"))}
	case "mg":
		return track{title: v("songName"), artist: v("singerName"), album: v("albumName"), pic: v("cover")}
	case "kg":
		return track{first(v("SongName"), v("OriSongName")), v("SingerName"), v("AlbumName"), v("FileHash"), v("AlbumID"), v("Image"), num(v("Duration"))}
	case "tx":
		return track{title: v("songname"), artist: artists(row, "singer"), album: v("albumname"), id: v("songmid"), release: v("albummid"), duration: num(v("interval"))}
	case "itunes":
		return track{v("trackName"), v("artistName"), v("collectionName"), v("trackId"), v("collectionId"), v("artworkUrl100"), num(v("trackTimeMillis")) / 1000}
	}
	return track{}
}

var dimensions = regexp.MustCompile(`(?i)/\d+x\d+[a-z]*\.`)
var dimensionsPrefix = regexp.MustCompile(`/\d+x\d+`)

func artwork(s string) string {
	if i := dimensions.FindStringIndex(s); i != nil {
		return s[:i[0]] + dimensionsPrefix.ReplaceAllString(s[i[0]:i[1]], "/600x600") + s[i[1]:]
	}
	return s
}
func secure(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "http://") {
		return "https://" + s[7:]
	}
	if strings.HasPrefix(s, "https://") {
		return s
	}
	return ""
}
func (r request) detail() string {
	if r.Source == "kw" {
		return secure(strings.ReplaceAll(r.Raw, ".kwcdn.kuwo.cn", ".kuwo.cn"))
	}
	var root object
	if decode([]byte(r.Raw), &root) {
		if a := list(root, "songs"); len(a) > 0 {
			return secure(str(a[0], "album", "picUrl"))
		}
	}
	return ""
}
func (r request) covers(tracks []track) object {
	if r.Source != "kw" {
		sort.SliceStable(tracks, func(i, j int) bool { return r.score(tracks[i]) > r.score(tracks[j]) })
	}
	var details []string
	for _, t := range tracks {
		var pic string
		switch r.Source {
		case "wy":
			if id := int64(num(t.id)); id > 0 {
				details = append(details, "https://music.163.com/api/song/detail/?ids="+escape("["+strconv.FormatInt(id, 10)+"]"))
			}
			if len(details) == 3 {
				return object{"details": details}
			}
		case "kw":
			id := t.id
			if strings.HasPrefix(strings.ToUpper(id), "MUSIC_") {
				id = id[6:]
			}
			if id != "" {
				return object{"details": []string{"https://artistpicserver.kuwo.cn/pic.web?corp=kuwo&type=rid_pic&pictype=500&size=500&rid=" + escape(id)}}
			}
		case "tx":
			if t.release != "" && t.release != "空" && t.release != "0" {
				pic = "https://y.gtimg.cn/music/photo_new/T002R500x500M000" + t.release + ".jpg"
			}
		case "mg":
			pic = secure(t.pic)
		case "kg":
			pic = secure(strings.ReplaceAll(t.pic, "{size}", "480"))
		case "itunes":
			if r.score(t)+1 >= 10 {
				pic = artwork(t.pic)
			}
		}
		if pic != "" {
			return object{"cover": pic}
		}
	}
	if len(details) > 0 {
		return object{"details": details}
	}
	return object{}
}

var paths = map[string][]string{"kg": {"data", "lists"}, "kw": {"abslist"}, "wy": {"result", "songs"}, "tx": {"data", "song", "list"}, "mg": {"musics"}, "itunes": {"results"}}

func (r request) parse() any {
	var body object
	if !decode([]byte(r.Raw), &body) {
		if r.Cover && r.Source == "kw" {
			return object{}
		}
		return nil
	}
	rows := list(body, paths[r.Source]...)
	if r.Source == "itunes" && !r.Cover && rows == nil {
		return nil
	}
	tracks := make([]track, 0, len(rows))
	hits := []object{}
	seen := map[track]bool{}
	for _, row := range rows {
		t := r.track(row)
		if r.Cover {
			tracks = append(tracks, t)
			continue
		}
		if r.Source == "itunes" {
			if str(row, "kind") != "song" || t.title == "" || seen[t] {
				continue
			}
			seen[t] = true
		} else if t.artist == "" && t.album == "" {
			continue
		}
		hit := object{"source": strings.ToUpper(r.Source)}
		for k, v := range map[string]string{"title": t.title, "artist": t.artist, "album": t.album} {
			if v != "" {
				hit[k] = v
			}
		}
		for k, v := range map[string]string{"candidateId": t.id, "releaseId": t.release} {
			if v != "" && (v != "0" || r.Source == "itunes") {
				hit[k] = r.Source + ":" + v
			}
		}
		if t.duration > 0 {
			hit["durationSec"] = t.duration
		}
		hits = append(hits, hit)
	}
	if r.Cover {
		return r.covers(tracks)
	}
	return object{"hits": hits}
}

func Dispatch(data []byte) []byte {
	var header struct{ Action, Stage string }
	if decode(data, &header) && header.Action == "workflow" {
		raw, _ := json.Marshal(workflow(data, header.Stage))
		return raw
	}
	var r request
	if !decode(data, &r) {
		return []byte("null")
	}
	var result any
	switch r.Action {
	case "catalog":
		result = r.catalog(data)
	case "qrc":
		result = qrcValue(r.Hex)
	case "writeback":
		result = writeback(data, r)
	case "text":
		result = textMatch(data, r)
	case "lyrics":
		result = r.lyrics()
	case "amll":
		result = r.amll()
	case "plan":
		result = r.plan()
	case "parse":
		result = r.parse()
	case "detail":
		result = r.detail()
	case "artwork":
		result = artwork(r.Value)
	}
	raw, _ := json.Marshal(result)
	return raw
}
