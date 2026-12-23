package main

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode"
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

func splitLyricLines(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return strings.Split(text, "\n")
}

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

func lyricSearchText(raw string) string {
	lower := strings.ToLower(raw)
	if strings.Contains(lower, "<tt") || strings.Contains(lower, "<body") {
		body := raw
		if match := lyricXMLBody.FindStringSubmatch(raw); match != nil {
			body = match[1]
		}
		body = lyricXMLIndent.ReplaceAllString(body, "><")
		body = lyricXMLBreaks.ReplaceAllString(body, "\n")
		body = lyricXMLTags.ReplaceAllString(body, "")
		return decodeLyricEntities(body)
	}
	lines := splitLyricLines(raw)
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		if lyricMetadataLine.MatchString(strings.TrimSpace(line)) {
			continue
		}
		line = lyricSquareMarkers.ReplaceAllString(line, "")
		line = lyricWordMarkers.ReplaceAllString(line, "")
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

func foldLyricRunes(runes []rune) []rune {
	folded := make([]rune, len(runes))
	for i, r := range runes {
		folded[i] = unicode.ToLower(r)
	}
	return folded
}

func lyricMatchIndex(line, query []rune) int {
	if len(query) == 0 || len(query) > len(line) {
		return -1
	}
	for start := 0; start+len(query) <= len(line); start++ {
		match := true
		for offset := range query {
			if line[start+offset] != query[offset] {
				match = false
				break
			}
		}
		if match {
			return start
		}
	}
	return -1
}

// matchLibraryLyrics 复刻原匹配器：仅检索歌词正文，返回围绕命中位置的片段。
func matchLibraryLyrics(raw, keyword string) (lyricSnippet, bool) {
	if strings.TrimSpace(raw) == "" {
		return lyricSnippet{}, false
	}
	query := lyricSpaces.ReplaceAllString(strings.TrimSpace(keyword), " ")
	if query == "" {
		return lyricSnippet{}, false
	}
	queryRunes := foldLyricRunes([]rune(query))
	text := lyricSearchText(raw)
	for _, line := range splitLyricLines(text) {
		clean := lyricSpaces.ReplaceAllString(strings.TrimSpace(line), " ")
		runes := []rune(clean)
		index := lyricMatchIndex(foldLyricRunes(runes), queryRunes)
		if index < 0 {
			continue
		}
		from := max(index-30, 0)
		to := min(index+len(queryRunes)+50, len(runes))
		prefix := ""
		if from > 0 {
			prefix = "…"
		}
		suffix := ""
		if to < len(runes) {
			suffix = "…"
		}
		end := min(index+len(queryRunes), len(runes))
		return lyricSnippet{
			Before:  prefix + string(runes[from:index]),
			Matched: string(runes[index:end]),
			After:   string(runes[end:to]) + suffix,
		}, true
	}
	return lyricSnippet{}, false
}

// searchLibraryLyrics 查询含歌词的曲库曲目并登记结果页，供歌词搜索结果播放使用。
func searchLibraryLyrics(ctx context.Context, keyword string) (searchPage, error) {
	term := strings.TrimSpace(keyword)
	if term == "" {
		return searchPage{}, errors.New("请输入记得的一句歌词")
	}
	type candidate struct {
		track  song
		lyrics string
	}
	var candidates []candidate
	err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id,title,coalesce(artist,''),coalesce(albumTitle,''),durationMs,coverUri,audioQuality,path,lyrics
 FROM songs WHERE missing=0 AND lyrics IS NOT NULL AND TRIM(lyrics) <> '' ORDER BY title COLLATE NOCASE ASC`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var track song
			var cover, quality sql.NullString
			var path, lyrics string
			if err := rows.Scan(&track.ID, &track.Title, &track.Artist, &track.Album, &track.DurationMs,
				&cover, &quality, &path, &lyrics); err != nil {
				return err
			}
			track.HasCover = cover.Valid && strings.TrimSpace(cover.String) != ""
			if quality.Valid {
				track.QualityLabel = quality.String
			} else {
				track.QualityLabel = audioFormat(path)
			}
			candidates = append(candidates, candidate{track: track, lyrics: lyrics})
		}
		return rows.Err()
	})
	if err != nil {
		return searchPage{}, err
	}
	page := searchPage{LyricSnippets: map[string]lyricSnippet{}, SongsWithLyrics: len(candidates)}
	ids := make([]string, 0)
	for _, item := range candidates {
		if snippet, ok := matchLibraryLyrics(item.lyrics, term); ok {
			page.Songs = append(page.Songs, item.track)
			page.LyricSnippets[item.track.ID] = snippet
			ids = append(ids, item.track.ID)
		}
	}
	page.PageID = registerLibrarySearchPage(ids)
	return page, nil
}
