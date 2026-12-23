package main

import (
	"regexp"
	"slices"
	"strings"
)

// 标准字段优先。安卓只从原始标签中补取下列别名，不把图片或无关元数据写入扫描记录。
var (
	titleFields    = []string{"title", "tit2", "©nam", "name"}
	artistFields   = []string{"artist", "tpe1", "©art", "author", "performer", "albumartist", "tpe2"}
	albumFields    = []string{"album", "talb", "©alb"}
	lyricFields    = []string{"lyrics", "unsyncedlyrics", "uslt", "sylt", "©lyr", "description", "desc"}
	scanFieldNames = slices.Concat(titleFields, artistFields, albumFields, lyricFields)
)

var ttmlTagRoot = regexp.MustCompile(`(?i)<(?:[a-z][\w.-]*:)?tt(?:\s|>)`)

type scanMetadata struct {
	Fields                        map[string]string
	Lossless                      bool
	Bits, SampleRate, BitrateKbps int
}

func (m scanMetadata) quality() string {
	switch {
	case m.Lossless && (m.Bits > 16 || m.SampleRate > 48000):
		return "Hi-Res"
	case m.Lossless:
		return "SQ"
	case m.BitrateKbps >= 256:
		return "HQ"
	case m.BitrateKbps > 0:
		return "标准"
	default:
		return ""
	}
}

func (m scanMetadata) first(names ...string) string {
	for _, name := range names {
		if text := strings.TrimSpace(m.Fields[name]); text != "" {
			return text
		}
	}
	return ""
}

func (m scanMetadata) tags(allowPlainLyrics bool) (title, artist, album, lyrics string) {
	title = m.first(titleFields...)
	artist = m.first(artistFields...)
	album = m.first(albumFields...)
	for _, key := range lyricFields {
		value := strings.TrimSpace(m.Fields[key])
		if value == "" {
			continue
		}
		if (allowPlainLyrics && key != "description" && key != "desc") ||
			(strings.Contains(value, "[") && strings.Contains(value, "]")) || ttmlTagRoot.MatchString(value) {
			lyrics = value
			break
		}
	}
	return
}
