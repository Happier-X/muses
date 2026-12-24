package metadata

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

func param(s string) string {
	var out strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			out.WriteRune(r)
		} else {
			out.WriteString(escape(string(r)))
		}
	}
	return out.String()
}
func TrackURI(platform, info, source, quality string) string {
	path := "muslx://" + platform + "/" + base64.RawURLEncoding.EncodeToString([]byte(info)) + "?src=" + param(source)
	if strings.TrimSpace(quality) != "" {
		path += "&q=" + param(quality)
	}
	return path
}
func parseURI(path string) object {
	raw, ok := strings.CutPrefix(path, "muslx://")
	if !ok {
		return nil
	}
	platform, tail, ok := strings.Cut(raw, "/")
	if !ok || strings.TrimSpace(platform) == "" {
		return nil
	}
	data, query, _ := strings.Cut(tail, "?")
	if strings.TrimSpace(data) == "" {
		return nil
	}
	info, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(strings.TrimSpace(data), "="))
	if err != nil {
		return nil
	}
	result := object{"platform": platform, "musicInfoJson": string(info), "sourceId": ""}
	for k, field := range map[string]string{"src": "sourceId", "q": "quality"} {
		for pair := range strings.SplitSeq(query, "&") {
			if v, ok := strings.CutPrefix(pair, k+"="); ok {
				text, err := url.PathUnescape(v)
				if err != nil {
					text = v
				}
				if strings.TrimSpace(text) != "" {
					result[field] = text
				}
				break
			}
		}
	}
	return result
}

var datePattern = regexp.MustCompile(`^[A-Za-z]{3}, (\d{1,2} [A-Za-z]{3} \d{4} \d{2}:\d{2}:)(\d{2}) (GMT|UTC|[+-]\d{4})$`)

func responseTime(s string) any {
	a := datePattern.FindStringSubmatch(strings.TrimSpace(s))
	if a == nil {
		return nil
	}
	z := a[3]
	if z == "GMT" || z == "UTC" {
		z = "+0000"
	}
	if z[1:3] > "23" || z[3:] > "59" || a[2] > "60" {
		return nil
	}
	t, err := time.Parse("2 Jan 2006 15:04:05 -0700", a[1]+"00 "+z)
	if err != nil || t.Year() < 1970 || t.Year() > 2100 {
		return nil
	}
	n, _ := strconv.Atoi(a[2])
	return t.UnixMilli() + int64(n)*1000
}
func playback(m object) any {
	doc := obj(m, "doc")
	switch m["cmd"] {
	case "date":
		return responseTime(val(m, "path"))
	case "parse":
		return parseURI(val(m, "path"))
	case "uri":
		return TrackURI(val(doc, "platform"), val(doc, "musicInfoJson"), val(doc, "sourceId"), val(doc, "quality"))
	case "config":
		repeat := "ALL"
		if val(doc, "repeatMode") == "one" {
			repeat = "ONE"
		}
		return object{"repeatMode": repeat, "shuffleEnabled": val(doc, "shuffleEnabled") == "true"}
	case "writeConfig":
		return object{"version": "1", "repeatMode": wire(doc["repeatMode"]), "shuffleEnabled": val(doc, "shuffleEnabled")}
	}
	if doc == nil {
		return nil
	}
	encoding := m["cmd"] == "write"
	removed := map[string]bool{}
	for _, id := range list(m, "remove") {
		removed[val(id)] = true
	}
	index, err := strconv.ParseInt(val(doc, "currentIndex"), 10, 32)
	if err != nil {
		index = -1
	}
	position, _ := strconv.ParseInt(val(doc, "positionMs"), 10, 64)
	out := object{}
	queued := map[string]bool{}
	var before int64
	for _, key := range []string{"items", "originalOrder", "shuffleOrder"} {
		items := list(doc, key)
		if key == "shuffleOrder" && items == nil {
			continue
		}
		rows := []object{}
		for _, item := range items {
			id, ok := scalar(get(item, "songId"))
			if !ok {
				continue
			}
			if removed[id] {
				if key == "items" && int64(len(rows))+before < index {
					before++
				}
				continue
			}
			if key == "items" {
				queued[id] = true
			}
			rows = append(rows, object{"songId": id})
		}
		out[key] = rows
	}
	id := val(doc, "currentSongId")
	if len(removed) > 0 {
		if removed[id] {
			index = -1
			position = 0
			id = ""
		} else {
			index = max(-1, min(index-before, int64(len(out["items"].([]object)))-1))
		}
	}
	if id != "" {
		out["currentSongId"] = id
	}
	out["currentIndex"] = index
	out["positionMs"] = max(0, position)
	if encoding {
		out["version"] = "1"
		out["currentIndex"] = strconv.FormatInt(index, 10)
		out["positionMs"] = strconv.FormatInt(position, 10)
	}
	online := []object{}
	seen := map[string]bool{}
	for _, v := range list(doc, "onlineSongs") {
		row := obj(v)
		id := val(row, "id")
		valid := true
		for _, k := range []string{"id", "sourceId", "path", "title", "artist", "album", "coverUri"} {
			if row[k] == nil && (k == "artist" || k == "album" || k == "coverUri") {
				continue
			}
			if _, ok := row[k].(string); !ok {
				valid = false
			}
		}
		if n, exists := row["durationMs"]; exists {
			if number, ok := n.(json.Number); !ok {
				valid = false
			} else if _, err := number.Int64(); err != nil {
				valid = false
			}
		}
		if !valid || removed[id] || encoding && (!queued[id] || seen[id] || parseURI(val(row, "path")) == nil) {
			continue
		}
		seen[id] = true
		online = append(online, row)
	}
	out["onlineSongs"] = online
	return out
}
