package main

import (
	"strings"
	"testing"
	"unicode/utf8"
)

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
		{"[12000,2000](12000,500,0)我(12500,500,0)不难过 [真的]", "我不难过", true},
		{"正文", "  ", false},
	} {
		if _, ok := matchLibraryLyrics(tc.raw, tc.query); ok != tc.want {
			t.Errorf("关键词 %q 匹配结果 %v", tc.query, ok)
		}
	}
}
