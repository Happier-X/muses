package main

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"
)

func BenchmarkSearchLibraryLyrics(b *testing.B) {
	db, _ := testRoomLibrary(b)
	raw := strings.Repeat("[00:01.00]样本行 Sample 123\n", 60)
	_, err := db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<500)
 INSERT INTO songs(id,sourceId,sourceType,path,title,durationMs,durationSec,tagsVersion,missing,lyrics)
 SELECT 'song'||i,'l','LOCAL',i||'.flac','曲目'||i,1000,1,1,0,
 CASE WHEN i%10=0 THEN '[00:00]目标'||char(10) ELSE '' END || ? FROM seq`, raw)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		page, err := searchLibraryLyrics(b.Context(), "目标")
		if err != nil || len(page.Songs) != 50 || page.SongsWithLyrics != 500 {
			b.Fatal(err, len(page.Songs), page.SongsWithLyrics)
		}
	}
}

func matchLibraryLyrics(raw, keyword string) (lyricSnippet, bool) {
	return newLyricQuery(keyword).match(context.Background(), raw)
}

func TestLyricQueryCancellationAndLineBreaks(t *testing.T) {
	query := newLyricQuery("目标")
	raw := "\r\n[ti:目标]\r\n\r上一行\n\n[00:01]第一处目标\r第二处目标"
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, ok := query.match(ctx, raw); ok {
		t.Fatal("已取消的查询仍返回了歌词")
	}
	got, ok := query.match(t.Context(), raw)
	if !ok || got != (lyricSnippet{Before: "第一处", Matched: "目标"}) {
		t.Fatal("混合换行符应保留首个正文匹配", got)
	}
}

func TestLyricQueryUnicodeOffsets(t *testing.T) {
	query := newLyricQuery(" k\tX ")
	got, ok := query.match(t.Context(), "[ti:K X]\r\n首行\r[00:03]K前K  X后\nK X")
	if !ok || got != (lyricSnippet{Before: "K前", Matched: "K X", After: "后"}) {
		t.Fatalf("大小写转换后应保留原文和首个命中位置，得到 %+v", got)
	}
}

func TestMatchLibraryLyricsStripsMarkersAndKeepsSnippet(t *testing.T) {
	snippet, ok := matchLibraryLyrics("[ti:晴天]\n[00:01.00]喜欢晴天这首歌", "晴天")
	if !ok || snippet.Before != "喜欢" || snippet.Matched != "晴天" || snippet.After != "这首歌" {
		t.Fatalf("LRC 匹配不正确：%+v %v", snippet, ok)
	}
	snippet, ok = matchLibraryLyrics("[00:01.00]<00:01.000>Hello<00:01.200>   <00:01.500>World", "hello world")
	if !ok || snippet.Matched != "Hello World" {
		t.Fatalf("逐字标记或空格归一不正确：%+v %v", snippet, ok)
	}
	snippet, ok = matchLibraryLyrics("<tt><body><p>喜欢&#26228;&#22825;的&amp;歌</p></body></tt>", "晴天")
	if !ok || snippet.Before != "喜欢" || snippet.Matched != "晴天" || snippet.After != "的&歌" {
		t.Fatalf("TTML 正文匹配不正确：%+v %v", snippet, ok)
	}
	if _, ok := matchLibraryLyrics("   ", "歌词"); ok {
		t.Fatal("空歌词不应匹配")
	}
}

func BenchmarkLyricQueryLongLine(b *testing.B) {
	raw := strings.Repeat("前", 8000) + "目标" + strings.Repeat("后", 8000)
	query := newLyricQuery("目标")
	b.ReportAllocs()
	for b.Loop() {
		got, ok := query.match(b.Context(), raw)
		if !ok || got.Matched != "目标" {
			b.Fatal(got)
		}
	}
}

func TestLyricQueryRepairsInvalidUTF8InSnippet(t *testing.T) {
	for _, tc := range []struct {
		raw, term string
		want      lyricSnippet
	}{
		{"前\xff\xfeK星\x80后", "k星", lyricSnippet{"前��", "K星", "�后"}},
		{"前\xff后", "�", lyricSnippet{"前", "�", "后"}},
		{strings.Repeat("甲", 30) + "\xff命中\xfe" + strings.Repeat("乙", 50), "命中",
			lyricSnippet{"…" + strings.Repeat("甲", 29) + "�", "命中", "�" + strings.Repeat("乙", 49) + "…"}},
	} {
		if got, ok := matchLibraryLyrics(tc.raw, tc.term); !ok || got != tc.want {
			t.Fatalf("损坏字节应逐个替换并保留高亮边界，得到 %+q，预期 %+q", got, tc.want)
		}
	}
}

func TestLyricQuerySnippetUnicodeEdges(t *testing.T) {
	for _, size := range []int{0, 1, 29, 30, 31, 8000} {
		before := strings.Repeat("🎵", size)
		after := strings.Repeat("后", size+20)
		got, ok := matchLibraryLyrics(before+"K星"+after, "k星")
		if size > 30 {
			before = "…" + strings.Repeat("🎵", 30)
			after = strings.Repeat("后", 50) + "…"
		}
		if !ok || got != (lyricSnippet{Before: before, Matched: "K星", After: after}) {
			t.Fatalf("前文长度 %d 时片段不正确 %+v", size, got)
		}
	}
}

func TestMatchLibraryLyricsTruncatesLongLine(t *testing.T) {
	raw := strings.Repeat("前", 40) + "命中" + strings.Repeat("后", 60)
	snippet, ok := matchLibraryLyrics(raw, "命中")
	if !ok || snippet.Matched != "命中" || !strings.HasPrefix(snippet.Before, "…") || !strings.HasSuffix(snippet.After, "…") {
		t.Fatalf("截取结果不正确：%+v %v", snippet, ok)
	}
	if utf8.RuneCountInString(snippet.Before) != 31 || utf8.RuneCountInString(snippet.After) != 51 {
		t.Fatal(utf8.RuneCountInString(snippet.Before), utf8.RuneCountInString(snippet.After))
	}
}

func TestSearchLibraryLyricsReturnsSnippetsAndQueue(t *testing.T) {
	db, _ := testRoomLibrary(t)
	if _, err := db.Exec(`INSERT INTO songs(id,sourceId,sourceType,path,title,durationMs,durationSec,tagsVersion,missing,lyrics,audioQuality)
 VALUES
 ('l1','l','LOCAL','/l1.flac','晴天',1000,1,1,0,'[00:01]喜欢晴天这首歌','FLAC'),
 ('l2','l','LOCAL','/l2.flac','其他',1000,1,1,0,'[00:01]另一首歌词',NULL),
 ('l3','l','LOCAL','/l3.flac','缺失',1000,1,1,1,'晴天',NULL),
 ('l4','l','LOCAL','/l4.flac','空白',1000,1,1,0,'   ',NULL);`); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	page, err := searchLibraryLyrics(ctx, " 晴天 ")
	if err != nil {
		t.Fatal(err)
	}
	if page.PageID == "" || len(page.Songs) != 1 || page.Songs[0].ID != "l1" || page.Songs[0].QualityLabel != "FLAC" ||
		page.SongsWithLyrics != 2 {
		t.Fatalf("歌词搜索结果不正确：%+v", page)
	}
	snippet, ok := page.LyricSnippets["l1"]
	if !ok || snippet.Before != "喜欢" || snippet.Matched != "晴天" || snippet.After != "这首歌" {
		t.Fatal(snippet, ok)
	}
	if id, ids, err := libraryQueue(ctx, map[string]string{"scope": "lyrics", "pageId": page.PageID, "songId": "l1"}); err != nil || id != "l1" || len(ids) != 1 || ids[0] != "l1" {
		t.Fatal(id, ids, err)
	}
	if _, err := searchLibraryLyrics(ctx, "   "); err == nil || err.Error() != "请输入记得的一句歌词" {
		t.Fatal(err)
	}
}

func TestLibraryLyricsBoundaries(t *testing.T) {
	const xml = "<tt><head>测试作者</head><body><p><span>我</span>\n  <span>不难过</span></p>\n<p>下一句</p></body></tt>"
	const lrc = "[ar:孙燕姿]\n[00:12.00]又站在你家的门口"
	for _, tc := range []struct {
		raw, query string
		want       bool
	}{
		{xml, "我不难过", true}, {xml, "不难过下一句", false}, {xml, "测试作者", false},
		{lrc, "孙燕姿", false}, {lrc, "00:12", false}, {lrc, "你家的门口", true},
		{"[00:01][00:04]甲[00:05]乙", "甲乙", true},
		{"甲[00:03]乙", "甲乙", true},
		{"[12000,2000](12000,500,0)我(12500,500,0)不难过 [真的]", "我不难过", true},
		{"正文", "  ", false},
	} {
		if _, ok := matchLibraryLyrics(tc.raw, tc.query); ok != tc.want {
			t.Errorf("关键词 %q 匹配结果 %v", tc.query, ok)
		}
	}
}
