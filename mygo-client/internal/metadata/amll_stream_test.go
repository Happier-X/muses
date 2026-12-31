package metadata

import (
	"encoding/base64"
	"strings"
	"testing"
)

const amllRow = `{"rawLyricFile":"样本.ttml","metadata":[["musicName",["曲名甲"]],["artists",["歌手"]]]}`

func TestAmllByteBoundaries(t *testing.T) {
	data := []byte(amllRow + "\r\n无效行\n" + strings.Replace(amllRow, "甲", "乙", 1))
	for i := 0; i <= len(data); i++ {
		b := indexBuilder{idx: newIndex()}
		if !b.feed(data[:i], false) || !b.feed(data[i:], false) || !b.feed(nil, true) {
			t.Fatalf("分块位置 %d 解析失败", i)
		}
		rows := b.idx.entries
		if len(rows) != 2 || rows[0].Title != "曲名甲" || rows[1].Title != "曲名乙" || rows[1].File != "样本.ttml" {
			t.Fatalf("分块位置 %d: %+v", i, rows)
		}
	}
}

func TestAmllImportAndRelease(t *testing.T) {
	q := request{Session: t.Name(), SongID: "1", Title: "曲名甲"}
	send := func(stage, data string) bool {
		return (request{Session: q.Session, Stage: stage, Raw: data}).amllIndex()
	}
	chunk := func(data string) bool { return send("chunk", base64.StdEncoding.EncodeToString([]byte(data))) }
	if !send("begin", "") || !chunk(amllRow+"\n") || get(q.amll(), "index") != true {
		t.Fatal("未完成的索引提前可见")
	}
	if !send("finish", "") || str(q.amll(), "file") != "样本.ttml" {
		t.Fatal("首次导入失败")
	}
	replacement := strings.Replace(amllRow, "样本", "新样本", 1)
	for _, stage := range []string{"discard", "chunk"} {
		if !send("begin", "") || !chunk(replacement+"\n") || send(stage, "!") != (stage == "discard") || send("finish", "") || str(q.amll(), "file") != "样本.ttml" {
			t.Fatal("中断后没有保留完整索引", stage)
		}
	}
	if !send("begin", "") || !chunk(replacement) {
		t.Fatal("重试失败")
	}
	fetched := q
	fetched.Stage = "fetched"
	fetched.Raw = "<tt></tt>"
	fetched.amll()
	if str(q.amll(), "ttml") == "" {
		t.Fatal("缓存未生效")
	}
	ClearLyricMemos()
	if get(q.amll(), "index") != true {
		t.Fatal("未释放已完成索引与缓存")
	}
	if !send("finish", "") || str(q.amll(), "file") != "新样本.ttml" {
		t.Fatal("内存告警打断了导入")
	}
	ClearLyricMemos()
}

func TestAmllCacheByteBudget(t *testing.T) {
	db := database{cache: map[cacheKey]cached{}}
	a, b := cacheKey{song: "甲"}, cacheKey{song: "乙"}
	save := func(key cacheKey, n int) { db.save(key, object{"ttml": strings.Repeat("a", n)}, 0) }
	save(a, lyricMemoLimit)
	if db.bytes != lyricMemoLimit {
		t.Fatal("预算边界错误")
	}
	save(b, 1)
	if db.bytes != 1 || len(db.cache) != 1 || db.order[0] != b {
		t.Fatal("未按字节数淘汰")
	}
	save(b, lyricMemoLimit+1)
	if db.bytes != 0 || len(db.cache) != 0 || len(db.order) != 0 {
		t.Fatal("超限内容或旧版本仍驻留")
	}
}

func TestPlatformSearchExactIDsAndFallback(t *testing.T) {
	const id = "9007199254740993"
	for _, tc := range []struct{ source, raw, stage, value, backup string }{
		{"wy", `{"result":{"songs":[{"id":9007199254740993,"name":"曲名"}]}}`, "wyBody", id, "wyPublic"},
		{"tx", `{"data":{"song":{"list":[{"songid":9007199254740993,"songmid":"mid","songname":"曲名"}]}}}`, "txWords", "mid", "txBody"},
	} {
		q := request{Source: tc.source, Stage: "platformSearch", Title: "曲名", Raw: tc.raw}
		step := q.lyrics()
		if str(step, "stage") != tc.stage || str(step, "value") != tc.value || str(step, "body") == "" || tc.source == "tx" && !strings.Contains(str(step, "body"), id) {
			t.Fatalf("%s 歌曲编号或请求体错误", tc.source)
		}
		q.Stage, q.Value, q.Raw = tc.stage, tc.value, "{"
		fallback := q.lyrics()
		if fallback["invalid"] != true || str(fallback, "stage") != tc.backup || !strings.Contains(str(fallback, "url"), tc.value) || fallback["body"] != nil {
			t.Fatalf("%s 异常响应未正确回退", tc.source)
		}
	}
}
