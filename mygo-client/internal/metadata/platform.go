package metadata

import (
	"encoding/base64"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var wordStart = regexp.MustCompile(`(?m)^\[\d+,\d+\]`)
var wordPair = regexp.MustCompile(`\(\d+,\d+\)`)
var callbackStart = regexp.MustCompile(`^\s*\w*\(`)
var callbackEnd = regexp.MustCompile(`\)\s*;?\s*$`)
var txHeaders = map[string]string{"User-Agent": "Mozilla/5.0 (iPhone; CPU iPhone OS 14_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/14.0 Mobile/15E148 Safari/604.1", "Referer": "https://y.qq.com/", "Accept": "application/json,text/plain,*/*"}

func (r request) platform(raw any) object {
	if r.Stage == "wyBody" || r.Stage == "wyPublic" {
		yrc := str(raw, "yrc", "lyric")
		result := timed(str(raw, "lrc", "lyric"))
		for line := range strings.SplitSeq(yrc, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "{") {
				continue
			}
			if wordStart.MatchString(line) && strings.Contains(yrc, "(") {
				result = object{"text": yrc, "format": "YRC"}
			}
			break
		}
		if len(result) > 0 {
			if t := str(raw, "tlyric", "lyric"); hasTime.MatchString(t) {
				result["translation"] = t
			}
			return result
		}
		if r.Stage == "wyPublic" {
			return object{}
		}
		return next("wyPublic", "https://music.163.com/api/song/lyric?id="+url.QueryEscape(r.Value)+"&lv=-1&kv=-1&tv=-1&rv=-1&yv=1", wyHeaders())
	}
	if r.Stage == "txBody" {
		var body object
		if !decode([]byte(callbackEnd.ReplaceAllString(callbackStart.ReplaceAllString(r.Raw, ""), "")), &body) {
			return object{}
		}
		text := str(body, "qrc")
		if !strings.Contains(text, "(") || !strings.Contains(text, "[") {
			text = str(body, "lyric")
			if !hasTime.MatchString(text) {
				data, err := base64.StdEncoding.DecodeString(text)
				if err != nil {
					data, _ = base64.RawStdEncoding.DecodeString(text)
				}
				text = string(data)
			}
			if !hasTime.MatchString(text) {
				return object{}
			}
		}
		if wordStart.MatchString(text) && wordPair.MatchString(text) {
			return object{"format": "QRC", "text": text}
		}
		return timed(text)
	}
	if r.Stage == "txFallback" {
		return next("txBody", "https://c.y.qq.com/lyric/fcgi-bin/fcg_query_lyric_new.fcg?songmid="+url.QueryEscape(r.Value)+"&format=json&nobase64=1&g_tk=5381&loginUin=0&hostUin=0&inCharset=utf8&outCharset=utf-8&notice=0&platform=yqq.json&needNewCode=0", txHeaders)
	}
	id, song := r.Value, r.SongID
	if r.Stage == "" && id == "" {
		plan, ok := r.plan().(object)
		if !ok {
			return object{}
		}
		plan["stage"] = "platformSearch"
		if r.Source == "tx" {
			plan["headers"] = txHeaders
		}
		return plan
	}
	if r.Stage == "platformSearch" {
		score := -1
		for _, v := range compatibleRows(raw, paths[r.Source]...) {
			t := r.track(v)
			if t.id == "" {
				continue
			}
			if r.Source == "wy" {
				if num(t.id) <= 0 {
					continue
				}
				var parts []string
				for _, a := range list(v, "artists") {
					if n := str(a, "name"); n != "" {
						parts = append(parts, n)
					}
				}
				t.artist = strings.Join(parts, " / ")
				t.id = strconv.FormatInt(int64(num(t.id)), 10)
			} else {
				t.duration = 0
			}
			if n := r.lyricScore(t); n > score {
				score = n
				id = t.id
				song = ""
				if s := num(str(v, "songid")); s > 0 {
					song = strconv.FormatInt(int64(s), 10)
				}
			}
		}
	}
	if id == "" {
		return object{}
	}
	if r.Source == "wy" {
		return object{"stage": "wyPrivate", "value": id}
	}
	if song != "" {
		return object{"stage": "txPrivate", "value": id, "songId": song}
	}
	r.Stage = "txFallback"
	r.Value = id
	return r.platform(nil)
}
func wyHeaders() any { return (request{Source: "wy", Title: "-"}).plan().(object)["headers"] }
func compatibleRows(raw any, path ...string) []any {
	v := get(raw, path...)
	if a := list(v); a != nil {
		return a
	}
	return list(v, path[len(path)-1])
}
