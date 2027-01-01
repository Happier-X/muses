package main

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestLyricIndexMatchesDirectSearch(t *testing.T) {
	idx := newLyricSearchIndex()
	for _, tc := range []struct{ raw, keyword string }{
		{"[ti:目标]\r\n[00:01]K首行\r[00:02]前K  X后\n[00:03]K X", "k\tX"},
		{"[00:01]甲\r\n[00:02]乙", "甲乙"},
		{"[00:01]甲\r\n[00:02]乙", "乙"},
		{"[12000,2000](12000,500,0)我(12500,500,0)不难过 [真的]", "我不难过"},
		{"<tt><body><p>K</p><p>喜欢&#26228;&#22825;的&amp;歌</p></body></tt>", "晴天"},
		{"\xffK\n前\xff\xfeK星\x80后", "k星"},
		{strings.Repeat("🎵", 100) + "K星" + strings.Repeat("字", 100), "k星"},
	} {
		q := newLyricQuery(tc.keyword)
		want, found := q.match(t.Context(), tc.raw)
		for range 2 {
			got, ok := idx.match(t.Context(), q, tc.raw)
			if ok != found || got != want {
				t.Fatalf("索引与逐行匹配不一致，关键词 %q，得到 %+v，预期 %+v", tc.keyword, got, want)
			}
		}
	}
}

func TestLyricIndexBoundsAndCancellation(t *testing.T) {
	idx := newLyricSearchIndex()
	q := newLyricQuery("字")
	idx.match(t.Context(), q, "字")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, ok := idx.match(ctx, q, "字"); ok {
		t.Fatal("已取消的查询仍返回缓存内容")
	}
	if _, ok := idx.match(t.Context(), q, strings.Repeat("a", lyricIndexMaxSong)+"字"); !ok || len(idx.current) != 1 {
		t.Fatal("超长歌词应绕过索引并正常匹配")
	}
	idx.remaining = len("旧字")
	if _, ok := idx.match(t.Context(), q, "旧字"); !ok || len(idx.current) != 1 {
		t.Fatal("剩余空间不足以容纳正文时仍应匹配")
	}
	idx.remaining = 0
	if _, ok := idx.match(t.Context(), q, "新字"); !ok || len(idx.current) != 1 {
		t.Fatal("预算耗尽后仍应支持逐行匹配")
	}
}

func TestLyricIndexReloadsChangesAndOrder(t *testing.T) {
	db, _ := testRoomLibrary(t)
	if _, err := db.Exec(`INSERT INTO songs(id,sourceId,sourceType,path,title,durationMs,durationSec,tagsVersion,missing,lyrics)
 VALUES ('old','l','LOCAL','/1.flac','z',1000,1,1,0,'[00:01]旧词'),('same','l','LOCAL','/2.flac','A',1000,1,1,0,'[00:01]旧词')`); err != nil {
		t.Fatal(err)
	}
	page, err := searchLibraryLyrics(t.Context(), "旧词")
	if err != nil || len(page.Songs) != 2 || page.Songs[0].ID != "same" || len(*lastLyricTexts.Load()) != 1 {
		t.Fatal("相同歌词应共享索引并保留标题顺序", page, err)
	}
	if _, err := db.Exec(`UPDATE songs SET lyrics='[00:01]新词',title='新标题' WHERE id='old'; UPDATE songs SET missing=1 WHERE id='same'`); err != nil {
		t.Fatal(err)
	}
	page, err = searchLibraryLyrics(t.Context(), "旧词")
	if err != nil || len(page.Songs) != 0 || page.SongsWithLyrics != 1 {
		t.Fatal("不应继续匹配旧词或缺失歌曲", page, err)
	}
	page, err = searchLibraryLyrics(t.Context(), "新词")
	if err != nil || len(page.Songs) != 1 || page.Songs[0].Title != "新标题" || page.LyricSnippets["old"].Matched != "新词" {
		t.Fatal("未读取最新歌词或元数据", page, err)
	}
	if _, ok := (*lastLyricTexts.Load())["[00:01]旧词"]; ok {
		t.Fatal("已删除歌词仍留在索引中")
	}
}

func TestLyricIndexMemoryWarning(t *testing.T) {
	idx := newLyricSearchIndex()
	idx.match(t.Context(), newLyricQuery("字"), "字")
	clearLyricSearchIndex()
	idx.publish()
	if len(*lastLyricTexts.Load()) != 0 {
		t.Fatal("告警前启动的查询重新占用了缓存")
	}
}

func TestLyricIndexConcurrentSnapshots(t *testing.T) {
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for j := range 12 {
				idx := newLyricSearchIndex()
				raw := "[00:01]歌词" + strconv.Itoa((i+j)%3)
				got, ok := idx.match(t.Context(), newLyricQuery("歌词"), raw)
				if !ok || got.After != strconv.Itoa((i+j)%3) {
					t.Errorf("并发查询未命中本次歌词 %s", raw)
					return
				}
				idx.publish()
			}
		})
	}
	wg.Wait()
}

// 歌词各不相同，区分首次构建和更换关键词后的正文复用，避免重复样本放大收益。
func BenchmarkLyricIndexDistinct(b *testing.B) {
	db, _ := testRoomLibrary(b)
	raw := strings.Repeat("[00:01.00]样本行 Sample 123\n", 60)
	_, err := db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<500)
 INSERT INTO songs(id,sourceId,sourceType,path,title,durationMs,durationSec,tagsVersion,missing,lyrics)
 SELECT 'song'||i,'l','LOCAL',i||'.flac','曲目'||i,1000,1,1,0,
 ? || '[01:00]' || CASE WHEN i%10=0 THEN '目标' ELSE '结尾' END || i FROM seq`, raw)
	if err != nil {
		b.Fatal(err)
	}
	for _, mode := range []string{"首次", "复用"} {
		b.Run(mode, func(b *testing.B) {
			if mode == "复用" {
				if _, err := searchLibraryLyrics(b.Context(), "结尾"); err != nil {
					b.Fatal(err)
				}
			}
			for b.Loop() {
				if mode == "首次" {
					lastLyricTexts.Store(nil)
				}
				page, err := searchLibraryLyrics(b.Context(), "目标")
				if err != nil || len(page.Songs) != 50 || page.SongsWithLyrics != 500 {
					b.Fatal(err, len(page.Songs), page.SongsWithLyrics)
				}
			}
		})
	}
}
