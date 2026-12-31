package metadata

import (
	"muses/mygo-client/internal/contract"
	"reflect"
	"slices"
	"strconv"
	"testing"
)

func TestScrapeSingleTogglePlan(t *testing.T) {
	ids := make([]string, 130)
	for i := range ids {
		ids[i] = strconv.Itoa(i)
	}
	for _, tc := range []struct {
		cmd, id string
		index   int32
		step    string
	}{
		{"toggleChecked", "0", 0, "editOne"},
		{"toggleField", "64", 64, "editOne"},
		{"toggleChecked", "129", 129, "editOne"},
		{"toggleField", "不存在", 0, ""},
		{"setAllFields", "64", 0, "edit"},
		{"selectFields", "", 0, "edit"},
	} {
		body := object{"action": tc.cmd, "revision": 5, "id": tc.id}
		run := func(items []string, revision int) contract.ScrapeAction {
			return as[contract.ScrapeAction](step(t, "scrapeCommand", object{"items": items, "revision": revision, "body": body}))
		}
		got := run(ids, 5)
		want := []string{}
		if tc.step != "" {
			want = append(want, tc.step)
		}
		if got.Error != nil || !slices.Equal(got.Steps, want) || got.Index != tc.index {
			t.Fatalf("操作 %v 未按预期定位：%+v", body, got)
		}
		if stale := run(ids, 6); stale.Error == nil || len(stale.Steps) != 0 {
			t.Fatalf("旧版预览不应执行勾选：%+v", stale)
		}
		if tc.step == "editOne" {
			if duplicate := run(append(ids, tc.id), 5); !slices.Equal(duplicate.Steps, []string{"edit"}) {
				t.Fatalf("重复编号应保留原批量更新：%+v", duplicate)
			}
		}
	}
}

func TestScrapeSingleToggleSummary(t *testing.T) {
	rows := []object{
		{"songId": "甲", "matchedTitle": "标题", "checkedFields": []string{"title"}},
		{"songId": "乙", "editArtist": "手改", "matchedLyrics": "歌词", "currentTitle": "相同", "matchedTitle": "相同", "checkedFields": []string{}},
		{"songId": "丙", "coverUrl": "封面"},
	}
	summary := func(items any) []any {
		return step(t, "batch", object{"cmd": "summary", "items": items}).([]any)
	}
	for _, body := range []object{
		{"action": "toggleChecked", "id": "乙"},
		{"action": "toggleField", "id": "乙", "field": "lyrics"},
		{"action": "toggleField", "id": "乙", "field": "title"},
	} {
		edit := func(items []object) any {
			return step(t, "batch", object{"cmd": "action", "body": body, "items": items})
		}
		got := summary(rows)
		obj(got[1])["checkedFields"] = get(at(edit(rows[1:2]), 0), "checkedFields")
		if want := summary(edit(rows)); !reflect.DeepEqual(got, want) {
			t.Fatalf("单曲更新与整页结果不一致：%v", body)
		}
	}
}

func TestScrapeWriteOrder(t *testing.T) {
	items := make([]string, 66)
	items[0], items[63], items[64], items[65] = "z", "b", "c", "a"
	fields := object{}
	for _, id := range []string{"a", "b", "c", "z"} {
		fields[id] = []string{"title"}
	}
	action := as[contract.ScrapeAction](step(t, "scrapeCommand", object{
		"revision": 7, "items": items,
		"body": object{"action": "apply", "revision": 7, "fields": fields},
	}))
	if !slices.Equal(action.Order, []int32{63, 0, 65, 64}) {
		t.Fatalf("写回顺序应在每 64 行预览内按编号排列：%v", action.Order)
	}
}

func TestScrapeCheckedChanges(t *testing.T) {
	rows := []object{
		{"songId": "甲", "currentTitle": "旧", "matchedTitle": "匹配", "editTitle": "手改",
			"currentCoverUri": "旧封面", "coverUrl": "新封面", "matchedArtist": "未选", "checkedFields": []string{"artist"}},
		{"songId": "乙", "matchedLyrics": "歌词", "matchedAlbum": "专辑"},
	}
	fields := object{"甲": []string{"title", "cover"}, "乙": []string{"lyrics", "album"}}
	current := object{"甲": object{"title": "旧", "coverUri": "旧封面"}, "乙": object{}}
	check := func() any {
		return step(t, "checkSelection", object{"items": rows, "fields": fields, "current": current})
	}
	preview := step(t, "batch", object{"cmd": "byId", "items": rows, "selection": fields})
	previous := step(t, "batch", object{"cmd": "changes", "items": preview})
	want := object{"甲": object{"title": "手改", "coverRemoteUrl": "新封面"}, "乙": object{"lyrics": "歌词", "album": "专辑"}}
	if got := check(); !reflect.DeepEqual(got, previous) || !reflect.DeepEqual(got, want) {
		t.Fatalf("校验应直接产出原写回变更：%v，原结果 %v", got, previous)
	}
	for _, song := range []any{nil, object{"lyrics": "新歌词"}, object{"album": "新专辑"}} {
		current["乙"] = song
		if got := check(); got != nil {
			t.Fatalf("曲库变更后不得返回部分写回结果：%v", got)
		}
	}
	current["乙"] = object{}
	for _, names := range [][]string{{}, {"title"}, {"lyrics", "未知"}} {
		fields["乙"] = names
		if got := check(); got != nil {
			t.Fatalf("无效选择 %v 不应产生写回变更：%v", names, got)
		}
	}
}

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
