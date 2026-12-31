package metadata

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func TestRank(t *testing.T) {
	q := request{Title: "Love Story", Artist: "Taylor Swift", Duration: 200}
	for _, tc := range []struct {
		title, artist string
		seconds       float64
		score         int
		high          bool
	}{
		{"Love Story (Live)", "Taylor Swift", 205, 125, true},
		{"Love Story Deluxe Edition", "Taylor Swift", 200, 85, true},
		{"Love Story", "Taylor Swift", 206, 125, false},
		{"Love Story", "Else", 200, 0, false},
		{"Love Story Deluxe Edition", "", 0, 0, false},
		{"Unrelated", "Taylor Swift", 200, 0, false},
	} {
		score, high := rank(q, entry{Title: tc.title, Artists: []string{tc.artist}, Duration: tc.seconds})
		if score != tc.score || high != tc.high {
			t.Errorf("%+v: %d %v", tc, score, high)
		}
	}
	a := entry{Title: q.Title, Artists: []string{"其他歌手"}, File: "1.ttml"}
	if got, _ := best(q, []entry{a}); got.File != a.File {
		t.Fatal(got)
	}
	if _, score := best(q, []entry{a, a}); score != 0 {
		t.Fatal(score)
	}
	a.Artists = []string{q.Artist}
	if got, _ := best(q, []entry{{Title: "Love Story Deluxe", Artists: a.Artists}, a}); got.File != a.File {
		t.Fatal(got)
	}
}

const line = `{"metadata":[["musicName",["Love Story"]],["artists",["Taylor Swift","Ed"]],["album",["Fearless"]]],"rawLyricFile":"test.ttml"}`

func TestIndex(t *testing.T) {
	e, ok := parseEntry([]byte(line))
	if !ok || e.Title != "Love Story" || e.Album != "Fearless" || strings.Join(e.Artists, ",") != "Taylor Swift,Ed" {
		t.Fatal(e)
	}
	for _, v := range []string{"", "not json", `{"rawLyricFile":"x.ttml"}`} {
		if _, ok := parseEntry([]byte(v)); ok {
			t.Error(v)
		}
	}
	idx := newIndex()
	idx.add(e)
	idx.add(entry{Title: "爱"})
	for q, want := range map[string]int{"love story": 1, "My Love Story": 1, "爱": 1, "没有关系": 0} {
		if n := len(idx.candidates(q)); n != want {
			t.Error(q, n)
		}
	}
}
func TestAMLLCacheAndPath(t *testing.T) {
	q := request{Session: t.Name(), Title: "Love Story", SongID: "1"}
	install := func(raw string) {
		t.Helper()
		for _, stage := range []string{"begin", "chunk", "finish"} {
			if !(request{Session: q.Session, Stage: stage, Raw: base64.StdEncoding.EncodeToString([]byte(raw))}).amllIndex() {
				t.Fatal(stage)
			}
		}
	}
	install("")
	if str(q.amll(), "reason") != "NO_MATCH" {
		t.Fatal("空索引")
	}
	install(line)
	if str(q.amll(), "reason") != "NO_MATCH" {
		t.Fatal("未命中缓存")
	}
	q.Bypass = true
	if str(q.amll(), "file") != "test.ttml" {
		t.Fatal("人工重试未绕过缓存")
	}
	install(strings.Replace(line, "test.ttml", "../test.ttml", 1))
	if str(q.amll(), "reason") != "PARSE" {
		t.Fatal("路径校验失败")
	}
}
func TestPlans(t *testing.T) {
	for _, source := range []string{"kw", "kg", "tx", "mg", "wy", "itunes"} {
		r := request{Source: source, Title: "A & B", Artist: "张", Candidates: true, Album: "EXCLUDED"}
		url := str(r.plan(), "url")
		if !strings.Contains(url, "A%20%26%20B") || strings.Contains(url, "EXCLUDED") {
			t.Error(source, url)
		}
		if source != "itunes" && str(r.lyrics(), "url") == "" {
			t.Error(source)
		}
	}
	r := request{Source: "wy", Stage: "wyBody", Raw: `{"lrc":{"lyric":"[00:01.00]句子"}}`}
	b, _ := json.Marshal(r.lyrics())
	if !strings.Contains(string(b), "句子") {
		t.Fatal(string(b))
	}
}
func TestRollbackCompatibility(t *testing.T) {
	data := []byte(`{"action":"writeback","stage":"journal","document":{"entries":[{"songId":7,"songBefore":{"title":" 歌曲 ","lyricsSource":"online","metaSources":{"title":"manual","cover":"unknown"}}},{"songId":"2","songBefore":{"title":"x"},"changedFields":null},{"songId":"3","songBefore":{}}]}}`)
	var out object
	if !decode(Dispatch(data), &out) || len(list(out, "entries")) != 1 {
		t.Fatal(out)
	}
	row := list(out, "entries")[0].(object)
	if row["songId"] != "7" || row["fileSaved"] != true || row["coverWritten"] != true || row["fileSnapshotKnown"] != false || get(row, "songBefore", "title") != " 歌曲 " || get(row, "songBefore", "lyricsSource") != "ONLINE" || get(row, "songBefore", "metaSources", "title") != "MANUAL" {
		t.Error(row)
	}
}
