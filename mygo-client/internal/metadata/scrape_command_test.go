package metadata

import (
	"muses/mygo-client/internal/contract"
	"strconv"
	"testing"
)

func TestScrapeApplyBatches(t *testing.T) {
	for _, n := range []int{1, 32, 33, 64, 65} {
		var items []string
		fields := object{}
		for i := range n {
			id := "歌曲" + strconv.Itoa(n-i)
			items = append(items, "跳过"+id, id)
			fields[id] = []string{"title"}
		}
		action := as[contract.ScrapeAction](step(t, "scrapeCommand", object{
			"revision": 7, "items": items,
			"body": object{"action": "apply", "revision": 7, "fields": fields},
		}))
		if len(action.Steps) != 1 || action.Steps[0] != "apply" || len(action.Batches) != (n+31)/32 {
			t.Fatalf("选中 %d 首时计划异常：%+v", n, action)
		}
		for i, part := range action.Batches {
			want := min(32, n-i*32)
			if len(part.IDs) != want || len(part.Indices) != want {
				t.Fatalf("第 %d 批应有 %d 首：%+v", i, want, part)
			}
			for j, id := range part.IDs {
				index := (i*32+j)*2 + 1
				if int(part.Indices[j]) != index || id != items[index] {
					t.Fatalf("第 %d 批歌曲 %s 与预览位置 %d 不符", i, id, index)
				}
			}
		}
	}
}

func TestScrapeApplyRejectsStaleSelection(t *testing.T) {
	for _, items := range [][]string{{"甲"}, {"甲", "甲"}, {"甲", "乙", "乙"}} {
		result := obj(step(t, "scrapeCommand", object{
			"revision": 7, "items": items,
			"body": object{"action": "apply", "revision": 7, "fields": object{
				"甲": []string{"title"}, "乙": []string{"artist"},
			}},
		}))
		if result["error"] != "所选字段已变更，请重新确认" || result["steps"] != nil || result["batches"] != nil {
			t.Fatalf("预览 %v 不应进入写回：%v", items, result)
		}
	}
}
