package metadata

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"net/url"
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
	case "scan":
		if m["song"] == nil || m["tags"] == nil {
			return nil
		}
		return ScanPlaybackTags(as[contract.Song](m["song"]), as[contract.PlaybackTags](m["tags"]), int32(integer(m["version"])))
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

// ScanPlaybackTags 将安卓文件的完整标签快照写入缓存。空标签意味着文件已清除该项。
func ScanPlaybackTags(s contract.Song, t contract.PlaybackTags, version int32) contract.Song {
	nonblank := func(v *string) *string {
		if v != nil && strings.TrimSpace(*v) != "" {
			return v
		}
		return nil
	}
	if nonblank(t.Title) != nil {
		s.Title = *t.Title
	} else if !strings.HasPrefix(s.Path, "content://") {
		name, _, _ := strings.Cut(s.Path, "?")
		name = name[strings.LastIndex(name, "/")+1:]
		if dot := strings.LastIndex(name, "."); dot >= 0 {
			name = name[:dot]
		}
		if strings.TrimSpace(name) != "" {
			if decoded, err := url.PathUnescape(name); err == nil {
				name = decoded
			}
			s.Title = name
		}
	}
	if s.Lyrics != t.Lyrics && (s.Lyrics == nil || t.Lyrics == nil || *s.Lyrics != *t.Lyrics) {
		s.LyricsFormat = nil
	}
	s.Artist, s.Album, s.Lyrics = nonblank(t.Artist), nonblank(t.Album), nonblank(t.Lyrics)
	s.LyricsSource = nil
	if s.Lyrics != nil {
		s.LyricsSource = new(contract.LyricsSourceEmbedded)
	}
	s.MetaSources, s.CoverUri, s.TagsVersion = nil, t.CoverUri, version
	if t.AudioQuality != nil {
		s.AudioQuality = t.AudioQuality
	}
	if t.DurationMs > 0 {
		s.DurationMs, s.DurationSec = t.DurationMs, t.DurationMs/1000
	}
	return s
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
