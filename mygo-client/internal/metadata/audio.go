package metadata

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"net/url"
	"reflect"
	"strconv"
	"strings"
)

// 短曲及缺少可信时长的音频不按试听片段处理。
const MinPreviewCheckMS = 90_000

func IsTruncatedAudio(actual, expected int64) bool {
	// 小于原曲的 75%，按整数毫秒比较，避免乘法溢出。
	return actual > 0 && expected >= MinPreviewCheckMS &&
		actual < expected-20_000 && actual < expected-expected/4
}

func DownloadDurationFailure(actual, expected int64, reference string) string {
	if actual <= 0 {
		return ""
	}
	if expected <= 0 {
		ref := parseURI(reference)
		expected, _ = audioFlow(object{"cmd": "duration", "info": ref["musicInfoJson"]}).(int64)
	}
	if !IsTruncatedAudio(actual, expected) {
		return ""
	}
	return fmt.Sprintf("音源返回试听或截短片段（%d 秒，原曲 %d 秒），未保存，请更换音源后重试", actual/1000, expected/1000)
}

func audioFlow(m object) any {
	switch m["cmd"] {
	case "classify", "measure":
		depth, rate, bitrate := integer(m["bitDepth"]), integer(m["sampleRate"]), longValue(m["bitrate"])
		lossless := m["lossless"] == true
		if m["cmd"] == "measure" {
			if lossless && (depth <= 0 || rate <= 0) || !lossless && bitrate <= 0 {
				return nil
			}
			return object{"lossless": lossless, "bitDepth": depth, "sampleRate": rate, "bitrate": bitrate, "codec": strings.ToLower(val(m, "codec"))}
		}
		switch {
		case lossless && (depth > 16 || rate > 48000):
			return "Hi-Res"
		case lossless:
			return "SQ"
		case bitrate >= 256:
			return "HQ"
		case bitrate > 0:
			return "标准"
		}
		return nil
	case "label":
		path, _, _ := strings.Cut(val(m, "path"), "?")
		path, _, _ = strings.Cut(path, "#")
		ext := strings.ToUpper(path[strings.LastIndex(path, ".")+1:])
		switch ext {
		case "FLAC", "APE", "WAV", "AIFF", "AIF", "MP3", "AAC", "M4A", "OGG", "OPUS", "WMA":
			return ext
		}
		return nil
	case "duration":
		var info object
		if !decode([]byte(val(m, "info")), &info) {
			return nil
		}
		for _, key := range []string{"interval", "duration"} {
			parts := strings.Split(val(info, key), ":")
			if len(parts) > 3 {
				continue
			}
			var total int64
			for i, v := range parts {
				n, e := strconv.ParseInt(v, 10, 64)
				if e != nil || n < 0 || len(parts) > 1 && (n > 999 || i > 0 && n >= 60) {
					total = 0
					break
				}
				total = total*60 + n
			}
			if total > 0 {
				if total > 9223372036854775 {
					return nil
				}
				return total * 1000
			}
		}
	case "cover":
		s := obj(m, "song")
		if get(s, "metaSources", "cover") == nil && str(s, "coverUri") == "" && str(m, "uri") != "" {
			s["coverUri"] = m["uri"]
			return s
		}
	case "refresh":
		if m["tags"] == nil {
			return nil
		}
		before := as[contract.Song](m["song"])
		m["cmd"] = "scan"
		next := audioFlow(m)
		if !reflect.DeepEqual(before, as[contract.Song](next)) {
			return next
		}
		return audioFlow(object{"cmd": "cover", "song": m["song"], "uri": get(m, "tags", "coverUri")})
	case "scan":
		s, t := obj(m, "song"), obj(m, "tags")
		if t == nil || s == nil {
			return nil
		}
		if str(t, "title") != "" {
			s["title"] = t["title"]
		} else if path := val(s, "path"); !strings.HasPrefix(path, "content://") {
			name, _, _ := strings.Cut(path, "?")
			name = name[strings.LastIndex(name, "/")+1:]
			if dot := strings.LastIndex(name, "."); dot >= 0 {
				name = name[:dot]
			}
			if strings.TrimSpace(name) != "" {
				if decoded, e := url.PathUnescape(name); e == nil {
					name = decoded
				}
				s["title"] = name
			}
		}
		if s["lyrics"] != t["lyrics"] {
			s["lyricsFormat"] = nil
		}
		s["lyricsSource"] = nil
		for _, k := range []string{"artist", "album", "lyrics"} {
			s[k] = nil
			if str(t, k) != "" {
				s[k] = t[k]
			}
		}
		if s["lyrics"] != nil {
			s["lyricsSource"] = "EMBEDDED"
		}
		s["metaSources"], s["coverUri"], s["tagsVersion"] = nil, t["coverUri"], m["version"]
		if t["audioQuality"] != nil {
			s["audioQuality"] = t["audioQuality"]
		}
		if ms, e := strconv.ParseInt(val(t, "durationMs"), 10, 64); e == nil && ms > 0 {
			s["durationMs"], s["durationSec"] = ms, ms/1000
		}
		return s
	case "higher":
		return higherQuality(obj(m, "actual"), obj(m, "other"))
	case "report":
		for _, q := range contract.Qualities {
			if q.Key == m["key"] {
				m["label"] = q.Label
				m["selected"] = q.Name
				break
			}
		}
		return qualityReport(m)
	}
	return nil
}

func higherQuality(a, b object) bool {
	return a != nil && b != nil && as[contract.DownloadAudioQuality](a).HigherThan(as[contract.DownloadAudioQuality](b))
}
func qualityReport(m object) object {
	a := obj(m, "actual")
	format, label := strings.ToUpper(val(m, "format")), val(m, "label")
	if a == nil {
		return object{"label": format + "（音质未核实）", "warning": "实际文件为 " + format + "，无法核实音质，不能确认已达到所选「" + label + "」"}
	}
	lossless := a["lossless"] == true
	desc := "有损 · " + val(a, "bitrate") + " kbps"
	if lossless {
		desc = fmt.Sprintf("无损 · %s bit / %s Hz", val(a, "bitDepth"), val(a, "sampleRate"))
	}
	result := format + " · " + desc
	var warn any
	var mismatch bool
	switch m["selected"] {
	case "FLAC":
		mismatch = !lossless
	case "FLAC_24BIT", "HIRES":
		mismatch = !lossless || integer(a["bitDepth"]) < 24
	case "Q_128K", "Q_192K", "Q_320K":
		rate, _ := strconv.Atoi(strings.TrimSuffix(val(m, "key"), "k"))
		mismatch = !lossless && integer(a["bitrate"])*10 < rate*9
	}
	if mismatch {
		warn = "音质未达到所选「" + label + "」，实际下载为 " + result
	}
	return object{"label": result, "warning": warn}
}
