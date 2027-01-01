package main

import (
	"context"
	"database/sql"
	"errors"
	"iter"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	lyricSpaces        = regexp.MustCompile(`\s+`)
	lyricSquareMarkers = regexp.MustCompile(`\[(?:\d+:\d+(?:[.:]\d+)?|\d+,\d+)]`)
	lyricMetadataLine  = regexp.MustCompile(`^\[[a-zA-Z]+:.*\]$`)
	lyricWordMarkers   = regexp.MustCompile(`<\d+(?::\d+)*(?:[.,]\d+)?>|\(\d+,\d+(?:,\d+)?\)`)
	lyricXMLTags       = regexp.MustCompile(`<[^>]+>`)
	lyricXMLBody       = regexp.MustCompile(`(?is)<body\b[^>]*>([\s\S]*?)</body>`)
	lyricXMLBreaks     = regexp.MustCompile(`(?i)</p\s*>|<br\s*/?>`)
	lyricXMLIndent     = regexp.MustCompile(`>[ \t]*[\r\n]+\s*<`)
	lyricNumericEntity = regexp.MustCompile(`&#(x[0-9a-fA-F]+|[0-9]+);`)
)

func decodeLyricEntities(text string) string {
	out := lyricNumericEntity.ReplaceAllStringFunc(text, func(match string) string {
		value := match[2 : len(match)-1]
		var code int64
		var err error
		if strings.HasPrefix(value, "x") {
			code, err = strconv.ParseInt(value[1:], 16, 32)
		} else {
			code, err = strconv.ParseInt(value, 10, 32)
		}
		if err != nil || code < 0 || code > 0x10FFFF || (code >= 0xD800 && code <= 0xDFFF) {
			return match
		}
		return string(rune(code))
	})
	for _, replacement := range [][2]string{{"&lt;", "<"}, {"&gt;", ">"}, {"&quot;", "\""}, {"&apos;", "'"}, {"&amp;", "&"}} {
		out = strings.ReplaceAll(out, replacement[0], replacement[1])
	}
	return out
}

func normalizeLyricSpaces(text string) string {
	text = strings.TrimSpace(text)
	if strings.ContainsAny(text, "\t\n\r\f") || strings.Contains(text, "  ") {
		return lyricSpaces.ReplaceAllString(text, " ")
	}
	return text
}

func lyricXMLText(body string) string {
	if match := lyricXMLBody.FindStringSubmatch(body); match != nil {
		body = match[1]
	}
	body = lyricXMLIndent.ReplaceAllString(body, "><")
	body = lyricXMLBreaks.ReplaceAllString(body, "\n")
	body = lyricXMLTags.ReplaceAllString(body, "")
	return decodeLyricEntities(body)
}

func stripLyricMarkers(line string) string {
	if strings.Contains(line, "[") {
		if lyricMetadataLine.MatchString(strings.TrimSpace(line)) {
			return ""
		}
		// 常见的单时间戳行直接取原文后缀，避免为每行分配替换结果。
		if stamp := lyricSquareMarkers.FindString(line); stamp != "" {
			line = strings.TrimPrefix(line, stamp)
			if strings.Contains(line, "[") {
				line = lyricSquareMarkers.ReplaceAllString(line, "")
			}
		}
	}
	if strings.ContainsAny(line, "<(") {
		line = lyricWordMarkers.ReplaceAllString(line, "")
	}
	return line
}

type lyricQuery struct {
	text   string
	length int
}

func newLyricQuery(keyword string) lyricQuery {
	text := strings.ToLower(normalizeLyricSpaces(keyword))
	return lyricQuery{text, utf8.RuneCountInString(text)}
}

// 只定位需要展示的字符边界，避免把整行长歌词展开为字符数组。
func splitLyricRunes(text string, count int) (string, string) {
	for i := range text {
		if count == 0 {
			return text[:i], text[i:]
		}
		count--
	}
	return text, ""
}

// 直接搜索和索引共用正文提取规则，保留每行边界，避免跨句命中。
func lyricSearchLines(ctx context.Context, raw string) iter.Seq[string] {
	return func(yield func(string) bool) {
		xml := false
		if strings.Contains(raw, "<") {
			lower := strings.ToLower(raw)
			xml = strings.Contains(lower, "<tt") || strings.Contains(lower, "<body")
			if xml {
				raw = lyricXMLText(raw)
			}
		}
		// 直接切分原文，换关键词时不必扫描完当前歌曲的剩余歌词。
		for raw != "" {
			if ctx.Err() != nil {
				return
			}
			line := raw
			if i := strings.IndexAny(raw, "\r\n"); i >= 0 {
				line, raw = raw[:i], strings.TrimLeft(raw[i+1:], "\r\n")
			} else {
				raw = ""
			}
			if !xml {
				line = stripLyricMarkers(line)
			}
			if clean := normalizeLyricSpaces(line); clean != "" && !yield(clean) {
				return
			}
		}
	}
}

// 单曲或超出索引预算的歌词仍可逐行查找，命中后提前结束。
func (q lyricQuery) match(ctx context.Context, raw string) (lyricSnippet, bool) {
	if q.text == "" || ctx.Err() != nil {
		return lyricSnippet{}, false
	}
	for clean := range lyricSearchLines(ctx, raw) {
		lower := strings.ToLower(clean)
		if pos := strings.Index(lower, q.text); pos >= 0 {
			return q.snippet(clean, lower[:pos]), true
		}
	}
	return lyricSnippet{}, false
}

func (q lyricQuery) snippet(clean, prefix string) lyricSnippet {
	// 大小写转换可能改变字节长度，按字符位置截取原文。
	index := utf8.RuneCountInString(prefix)
	skipped, window := splitLyricRunes(clean, max(index-30, 0))
	before, rest := splitLyricRunes(window, min(index, 30))
	matched, rest := splitLyricRunes(rest, q.length)
	after, tail := splitLyricRunes(rest, 50)
	return buildLyricSnippet(before, matched, after, skipped != "", tail != "")
}

// 三段文字共享一份独立的可见片段。损坏字节逐个替换，保持与字符计数一致。
func buildLyricSnippet(before, matched, after string, leading, trailing bool) lyricSnippet {
	var text strings.Builder
	text.Grow(len(before) + len(matched) + len(after) + 2*len("…"))
	write := func(part string) {
		if utf8.ValidString(part) {
			text.WriteString(part)
			return
		}
		for _, r := range part {
			text.WriteRune(r)
		}
	}
	if leading {
		text.WriteString("…")
	}
	write(before)
	start := text.Len()
	write(matched)
	end := text.Len()
	write(after)
	if trailing {
		text.WriteString("…")
	}
	s := text.String()
	return lyricSnippet{Before: s[:start], Matched: s[start:end], After: s[end:]}
}

// searchLibraryLyrics 查询含歌词的曲库曲目并登记结果页，供歌词搜索结果播放使用。
func searchLibraryLyrics(ctx context.Context, keyword string) (searchPage, error) {
	query := newLyricQuery(keyword)
	if query.text == "" {
		return searchPage{}, errors.New("请输入记得的一句歌词")
	}
	page := searchPage{LyricSnippets: map[string]lyricSnippet{}}
	index := newLyricSearchIndex()
	var ids []string
	err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id,title,coalesce(artist,''),coalesce(albumTitle,''),durationMs,coverUri,audioQuality,
 CASE WHEN audioQuality IS NULL THEN path ELSE '' END,lyrics
 FROM songs WHERE missing=0 AND lyrics IS NOT NULL AND TRIM(lyrics) <> '' ORDER BY title COLLATE NOCASE ASC`)
		if err != nil {
			return err
		}
		defer rows.Close()
		var track song
		var cover, quality sql.NullString
		var path, lyrics string
		for rows.Next() {
			if err := rows.Scan(&track.ID, &track.Title, &track.Artist, &track.Album, &track.DurationMs,
				&cover, &quality, &path, &lyrics); err != nil {
				return err
			}
			page.SongsWithLyrics++
			snippet, ok := index.match(ctx, query, lyrics)
			if err := ctx.Err(); err != nil {
				return err
			}
			if !ok {
				continue
			}
			track.HasCover = cover.Valid && strings.TrimSpace(cover.String) != ""
			if quality.Valid {
				track.QualityLabel = quality.String
			} else {
				track.QualityLabel = audioFormat(path)
			}
			page.Songs = append(page.Songs, track)
			page.LyricSnippets[track.ID] = snippet
			ids = append(ids, track.ID)
		}
		return rows.Err()
	})
	if err != nil {
		return searchPage{}, err
	}
	if err := ctx.Err(); err != nil {
		return searchPage{}, err
	}
	index.publish()
	page.PageID = registerLibrarySearchPage(ids)
	return page, nil
}
