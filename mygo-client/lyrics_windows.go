package main

import (
	"cmp"
	"context"
	"database/sql"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

var storedStamp = regexp.MustCompile(`\[(\d+):(\d+(?:[.:]\d+)?)\]`)
var storedLatin = regexp.MustCompile(`[a-zA-Z]`)
var storedHan = regexp.MustCompile(`[㐀-鿿]`)
var storedWordTiming = regexp.MustCompile(`\[\d+,\d+\]|\(\d+,\d+,\d+\)|(?i:<tt\b|<lyrics?\b|<\?xml|LyricContent=)`)

// 与旧版已入库的普通 LRC 一致，保留同一行的多时间戳与独立译文开关。
func storedLRC(text string) []lyricLine {
	var lines []lyricLine
	for _, raw := range splitLyricLines(text) {
		matches := storedStamp.FindAllStringSubmatchIndex(raw, -1)
		if len(matches) == 0 {
			continue
		}
		body := strings.TrimSpace(raw[matches[len(matches)-1][1]:])
		if body == "" {
			continue
		}
		for _, m := range matches {
			minutes, err := strconv.ParseInt(raw[m[2]:m[3]], 10, 64)
			if err != nil {
				continue
			}
			seconds, err := strconv.ParseFloat(strings.Replace(raw[m[4]:m[5]], ":", ".", 1), 64)
			if err != nil {
				continue
			}
			lines = append(lines, lyricLine{MS: int64((float64(minutes)*60 + seconds) * 1000), Text: body})
		}
	}
	slices.SortStableFunc(lines, func(a, b lyricLine) int { return cmp.Compare(a.MS, b.MS) })
	result := lines[:0]
	for i, line := range lines {
		if i+1 < len(lines) {
			line.DurationMS = max(100, lines[i+1].MS-line.MS)
		} else {
			line.DurationMS = min(8000, max(2000, int64(len(utf16.Encode([]rune(line.Text))))*320))
		}
		if len(result) > 0 {
			prev := &result[len(result)-1]
			if prev.MS == line.MS && prev.Translation == "" && storedLatin.MatchString(prev.Text) && !storedHan.MatchString(prev.Text) && storedHan.MatchString(line.Text) && !strings.Contains(line.Text, "版权") && !strings.Contains(line.Text, "著作权") && !strings.Contains(line.Text, "翻译作品") {
				prev.Translation = line.Text
				prev.DurationMS = line.DurationMS
				continue
			}
		}
		result = append(result, line)
	}
	return result
}

func loadLyricDocument(ctx context.Context, id string, doc *lyrics) error {
	if !strings.HasPrefix(id, "online:") {
		var row songRow
		var found bool
		err := withLibrary(ctx, false, func(tx *sql.Tx) error {
			var err error
			row, found, err = loadSongRow(ctx, tx, id)
			return err
		})
		if err == nil && found && row.SourceType != "ONLINE" {
			raw, format := nullText(row.Lyrics), strings.ToLower(nullText(row.LyricsFormat))
			if strings.TrimSpace(raw) == "" {
				return nil
			}
			if (format == "lrc" || format == "" || format == "plain") && !storedWordTiming.MatchString(raw) {
				*doc = lyrics{Text: raw, Format: format, Lines: storedLRC(raw)}
				return nil
			}
		}
	}
	return media(ctx, "/lyrics", id, doc)
}
