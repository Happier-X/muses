package main

import (
	"cmp"
	"context"
	"database/sql"
	"html"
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

// 已入库文本只读曲库。在线会话与旧版库缺失的条目仍可向音源请求。
func loadLyricDocument(ctx context.Context, id string, doc *lyrics) error {
	var raw, format sql.NullString
	err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, "SELECT lyrics, lyricsFormat FROM songs WHERE id=?", id).Scan(&raw, &format)
	})
	if err == nil {
		*doc = lyrics{Text: raw.String, Format: strings.ToLower(format.String)}
		doc.Lines = storedLyrics(doc.Text, doc.Format)
		if len(doc.Lines) > 0 || !strings.HasPrefix(id, "online:") {
			return nil
		}
	}
	if !strings.HasPrefix(id, "online:") {
		if err == sql.ErrNoRows {
			return nil
		}
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return media(ctx, "/lyrics", id, doc)
}

var storedHeader = regexp.MustCompile("(?i)^\\[(bg:)?([0-9]{1,13}),([0-9]{1,13})\\]")
var storedParen = regexp.MustCompile("\\(([0-9]{1,13}),([0-9]{1,13})(?:,[0-9]+)?\\)")
var storedAngle = regexp.MustCompile("<([0-9]{1,13}),([0-9]{1,13}),[0-9]+>")
var qrcContent = regexp.MustCompile("(?is)lyriccontent\\s*=\\s*\"([^\"]*)\"")

func storedLyrics(raw, format string) []lyricLine {
	raw = strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
	if raw == "" {
		return nil
	}
	if format == "ttml" || strings.Contains(raw, "http://www.w3.org/ns/ttml") {
		if lines := parseStoredTTML(raw); len(lines) > 0 {
			return lines
		}
	}
	if m := qrcContent.FindStringSubmatch(raw); m != nil {
		raw = m[1]
		format = "qrc"
	}
	if format == "qrc" {
		raw = strings.NewReplacer("\\n", "\n", "\\r", "\r").Replace(html.UnescapeString(strings.TrimRight(raw, "\x00")))
	}
	if format == "qrc" || format == "krc" || format == "yrc" || storedWordTiming.MatchString(raw) || storedParen.MatchString(raw) {
		if lines := storedWordLines(raw, format); len(lines) > 0 {
			return lines
		}
	}
	return storedLRC(raw)
}

func storedWordLines(raw, format string) []lyricLine {
	var lines []lyricLine
	flipped := false
	for _, row := range splitLyricLines(raw) {
		text := strings.TrimSpace(row)
		header := storedHeader.FindStringSubmatch(text)
		var line lyricLine
		bg := false
		if header != nil {
			bg = header[1] != ""
			line.MS = number(header[2])
			line.DurationMS = max(1, number(header[3]))
			text = text[len(header[0]):]
		} else if strings.HasPrefix(text, "[") {
			continue
		}
		relative := storedAngle.MatchString(text)
		timing := storedParen
		if relative {
			timing = storedAngle
		}
		matches := timing.FindAllStringSubmatchIndex(text, -1)
		var body strings.Builder
		for i, m := range matches {
			end := len(text)
			if i+1 < len(matches) {
				end = matches[i+1][0]
			}
			word := text[m[1]:end]
			if word == "" {
				continue
			}
			at := number(text[m[2]:m[3]])
			if relative || format == "qrc" && at < line.MS {
				at += line.MS
			}
			duration := max(1, number(text[m[4]:m[5]]))
			line.Syllables = append(line.Syllables, lyricWord{Text: word, StartTimeMS: at, EndTimeMS: at + duration})
			body.WriteString(word)
		}
		if header == nil {
			if len(line.Syllables) == 0 {
				continue
			}
			line.MS = line.Syllables[0].StartTimeMS
			line.DurationMS = max(1, line.Syllables[len(line.Syllables)-1].EndTimeMS-line.MS)
		}
		line.Text = strings.TrimSpace(body.String())
		if len(matches) == 0 {
			line.Text = strings.TrimSpace(text)
		}
		if line.Text == "" {
			continue
		}
		if bg {
			if len(lines) > 0 {
				parent := &lines[len(lines)-1]
				line.AgentID, line.Flipped = parent.AgentID, parent.Flipped
				parent.Accompaniment = append(parent.Accompaniment, line)
			}
			continue
		}
		if format == "qrc" {
			if strings.HasPrefix(line.Text, ":") || strings.HasPrefix(line.Text, "：") || strings.HasSuffix(line.Text, ":") || strings.HasSuffix(line.Text, "：") {
				flipped = !flipped
			}
			line.AgentID = "qrc-Normal"
			if flipped {
				line.AgentID = "qrc-Flipped"
				line.Flipped = true
			}
		}
		lines = append(lines, line)
	}
	slices.SortStableFunc(lines, func(a, b lyricLine) int { return cmp.Compare(a.MS, b.MS) })
	return lines
}
