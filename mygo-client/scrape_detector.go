package main

import (
	"database/sql"
	"strings"
)

// 文件名占位本身不触发重刮。封面和歌词缺失时，即使忽略云端来源也需要补齐。
func needsScrape(row songRow, includeCloud bool) bool {
	for _, field := range []sql.NullString{row.Artist, row.AlbumTitle, row.Lyrics} {
		if !field.Valid || strings.TrimSpace(field.String) == "" {
			return true
		}
	}
	if !row.CoverURI.Valid {
		return true
	}
	if !includeCloud {
		return false
	}
	switch strings.ToLower(nullText(row.LyricsSource)) {
	case "scrape", "online":
		return true
	}
	for _, source := range []sql.NullString{row.MetaTitle, row.MetaArtist, row.MetaAlbum} {
		switch strings.ToLower(nullText(source)) {
		case "scrape", "cloud":
			return true
		}
	}
	return false
}
func scrapeCandidates(rows []songRow, includeCloud bool) []songRow {
	var result []songRow
	for _, row := range rows {
		if needsScrape(row, includeCloud) {
			result = append(result, row)
		}
	}
	return result
}
