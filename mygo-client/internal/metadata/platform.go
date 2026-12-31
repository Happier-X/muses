package metadata

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"muses/mygo-client/internal/lyric"
)

var wordStart = regexp.MustCompile(`(?m)^\[\d+,\d+\]`)
var wordPair = regexp.MustCompile(`\(\d+,\d+\)`)
var callbackStart = regexp.MustCompile(`^\s*\w*\(`)
var callbackEnd = regexp.MustCompile(`\)\s*;?\s*$`)
var txHeaders = map[string]string{"User-Agent": "Mozilla/5.0 (iPhone; CPU iPhone OS 14_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/14.0 Mobile/15E148 Safari/604.1", "Referer": "https://y.qq.com/", "Accept": "application/json,text/plain,*/*"}

// 两端沿用原有平台请求格式，宿主只执行请求并交回原始响应。
var txDesktopHeaders = map[string]string{
	"User-Agent":   "Mozilla/5.0 (Windows NT 10.0; WOW64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/86.0.4240.198 Safari/537.36",
	"Referer":      "https://y.qq.com",
	"Content-Type": "application/json",
	"Accept":       "application/json,text/plain,*/*",
}
var wyDesktopHeaders = map[string]string{
	"User-Agent":   "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/60.0.3112.90 Safari/537.36",
	"origin":       "https://music.163.com",
	"Referer":      "https://music.163.com/",
	"Content-Type": "application/x-www-form-urlencoded",
	"Accept":       "*/*",
}

func wyLyricRequest(value string) object {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return object{}
	}
	payload := fmt.Sprintf(`{"id":%d,"cp":false,"tv":-1,"lv":-1,"rv":-1,"kv":-1,"yv":1,"ytv":1,"yrv":-1}`, id)
	return object{"stage": "wyBody", "value": value, "url": "https://interface3.music.163.com/eapi/song/lyric/v1", "headers": wyDesktopHeaders, "body": "params=" + lyric.WyEapiParams("/api/song/lyric/v1", payload)}
}

func txLyricRequest(mid string, id int64) object {
	payload := fmt.Sprintf(`{"comm":{"ct":"19","cv":"1859","uin":"0"},"req":{"method":"GetPlayLyricInfo","module":"music.musichallSong.PlayLyricInfo","param":{"format":"json","crypt":1,"ct":19,"cv":1873,"interval":0,"lrc_t":0,"qrc":1,"qrc_t":0,"roma":1,"roma_t":0,"songID":%d,"trans":1,"trans_t":0,"type":-1}}}`, id)
	return object{"stage": "txWords", "value": mid, "url": "https://u.y.qq.com/cgi-bin/musicu.fcg", "headers": txDesktopHeaders, "body": payload}
}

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
	if r.Stage == "txWords" {
		if val(raw, "code") == "0" && val(raw, "req", "code") == "0" {
			if hex := str(raw, "req", "data", "lyric"); hex != "" {
				if text, _ := lyric.QrcDecode(hex).(*string); text != nil && strings.TrimSpace(*text) != "" {
					return object{"format": "QRC", "text": *text}
				}
			}
		}
		return txLineRequest(r.Value)
	}
	return r.platformTrack(raw)
}

func txLineRequest(mid string) object {
	return next("txBody", "https://c.y.qq.com/lyric/fcgi-bin/fcg_query_lyric_new.fcg?songmid="+url.QueryEscape(mid)+"&format=json&nobase64=1&g_tk=5381&loginUin=0&hostUin=0&inCharset=utf8&outCharset=utf-8&notice=0&platform=yqq.json&needNewCode=0", txHeaders)
}

func (r request) platformTrack(raw any) object {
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
				id, err := strconv.ParseInt(t.id, 10, 64)
				if err != nil || id <= 0 {
					continue
				}
				var parts []string
				for _, a := range list(v, "artists") {
					if n := str(a, "name"); n != "" {
						parts = append(parts, n)
					}
				}
				t.artist = strings.Join(parts, " / ")
				t.id = strconv.FormatInt(id, 10)
			} else {
				t.duration = 0
			}
			if n := r.lyricScore(t); n > score {
				score = n
				id = t.id
				song = ""
				if s, err := strconv.ParseInt(str(v, "songid"), 10, 64); err == nil && s > 0 {
					song = strconv.FormatInt(s, 10)
				}
			}
		}
	}
	if id == "" {
		return object{}
	}
	if r.Source == "wy" {
		return wyLyricRequest(id)
	}
	if n, err := strconv.ParseInt(song, 10, 64); err == nil {
		return txLyricRequest(id, n)
	}
	return txLineRequest(id)
}
func wyHeaders() any { return (request{Source: "wy"}).providerHeaders() }
func compatibleRows(raw any, path ...string) []any {
	v := get(raw, path...)
	if a := list(v); a != nil {
		return a
	}
	return list(v, path[len(path)-1])
}
