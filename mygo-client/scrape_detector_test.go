package main

import (
	"database/sql"
	"testing"
)

func TestScrapeCandidates(t *testing.T) {
	field := func(v string) sql.NullString { return sql.NullString{String: v, Valid: true} }
	base := songRow{ID: "ok", Title: "Untitled", Path: "/music/Untitled.mp3", Artist: field("歌手"), AlbumTitle: field("专辑"), Lyrics: field("歌词"), CoverURI: field("file:///c.jpg")}
	if needsScrape(base, true) {
		t.Fatal("仅标题与文件名相同不应触发重刮")
	}
	for _, name := range []string{"歌手", "专辑", "封面", "歌词", "空白歌词"} {
		row := base
		switch name {
		case "歌手":
			row.Artist = sql.NullString{}
		case "专辑":
			row.AlbumTitle = field(" ")
		case "封面":
			row.CoverURI = sql.NullString{}
		case "歌词":
			row.Lyrics = sql.NullString{}
		default:
			row.Lyrics = field("  ")
		}
		if !needsScrape(row, false) || !needsScrape(row, true) {
			t.Fatal(name)
		}
	}
	var rows []songRow
	for _, source := range []string{"online", "scrape", "cloud", "artist", "album"} {
		row := base
		row.ID = source
		switch source {
		case "cloud":
			row.MetaTitle = field("cloud")
		case "artist":
			row.MetaArtist = field("scrape")
		case "album":
			row.MetaAlbum = field("cloud")
		default:
			row.LyricsSource = field(source)
		}
		if !needsScrape(row, true) || needsScrape(row, false) {
			t.Fatal(source)
		}
		rows = append(rows, row, base)
	}
	got := scrapeCandidates(rows, true)
	if len(got) != 5 || got[0].ID != "online" || got[4].ID != "album" || rows[1].ID != "ok" {
		t.Fatal(got)
	}
}
