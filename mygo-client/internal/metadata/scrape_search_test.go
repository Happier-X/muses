package metadata

import (
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestScrapeAutomaticAndCandidates(t *testing.T) {
	query := object{"action": "scrape", "source": "kw", "title": "歌曲", "artist": "歌手", "album": "专辑", "stage": "search",
		"raw": `{"abslist":[{"SONGNAME":"歌曲","ARTIST":"歌手","ALBUM":"其他","MUSICRID":"1"},{"SONGNAME":"歌曲","ARTIST":"歌手","ALBUM":"专辑","MUSICRID":"2"},{"SONGNAME":"歌曲","ARTIST":"歌手","ALBUM":"专辑","MUSICRID":"3"}]}`}
	for _, tc := range []struct {
		dim   string
		count int
		id    string
	}{{"best", 1, "kw:2"}, {"candidates", 3, "kw:1"}} {
		query["dimension"] = tc.dim
		input, _ := json.Marshal(query)
		var result object
		if !decode(Dispatch(input), &result) || len(list(result, "hits")) != tc.count || val(at(result, 0, "hits"), "candidateId") != tc.id {
			t.Fatal(result)
		}
	}
}

func TestScrapeCatalogCacheFields(t *testing.T) {
	r := request{Session: t.Name(), Source: "gd", Title: "同名歌曲", Artist: "歌手", Stage: "search", Dimension: "candidates", Now: 10}
	scope := "catalog:gd:" + r.Session
	defer memo(object{"cmd": "clear", "scope": scope})
	r.Raw = `[{"name":"同名歌曲","artist":["歌手"],"id":12345678901234567890,"pic_id":"123","unused":"无关字段"}]`
	if r.scrape() == nil {
		t.Fatal("目录无效")
	}
	memos.Lock()
	bucket := memos.buckets[scope]
	var saved string
	if bucket != nil && bucket.order.Len() == 1 {
		saved = string(bucket.order.Front().Value.(memoEntry).raw)
	}
	memos.Unlock()
	if saved == "" || strings.Contains(saved, "无关字段") {
		t.Fatal(saved)
	}
	r.Raw = ""
	r.Stage = "lookup"
	r.Dimension = "lyrics"
	if details, ok := get(r.scrape(), "details").([]string); !ok || len(details) != 1 || !strings.HasSuffix(details[0], "id=12345678901234567890") {
		t.Fatal(details)
	}
	r.Dimension = "cover"
	if get(r.scrape(), "hits") != nil {
		t.Fatal("封面查询不应返回文本候选")
	}
	r.Artist = ""
	if len(obj(r.scrape())) != 0 {
		t.Fatal("缺少歌手时不能查封面")
	}
}

func TestScrapeMalformedReply(t *testing.T) {
	for _, body := range []string{"", "[]xxx", "{}", "null"} {
		r := request{Session: t.Name(), Source: "gd", Title: "歌曲", Stage: "search", Dimension: "candidates", Raw: body}
		if r.scrape() != nil {
			t.Fatal(body)
		}
		r.Stage = "lookup"
		if val(r.scrape(), "url") == "" {
			t.Fatal("异常响应被缓存")
		}
	}
	memo(object{"cmd": "clear", "scope": "catalog:gd:" + t.Name()})
}

func TestCatalogConcurrentPermits(t *testing.T) {
	session := t.Name()
	defer func() {
		catalogWindows.Lock()
		delete(catalogWindows.sessions, session)
		catalogWindows.Unlock()
	}()
	var wg sync.WaitGroup
	var accepted atomic.Int32
	for range 100 {
		wg.Go(func() {
			if catalogPermit(session, 500000) {
				accepted.Add(1)
			}
		})
	}
	wg.Wait()
	if accepted.Load() != 50 {
		t.Fatalf("并发放行 %d 次", accepted.Load())
	}
}
