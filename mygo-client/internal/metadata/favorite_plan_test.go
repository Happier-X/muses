package metadata

import (
	"slices"
	"strconv"
	"testing"
)

func crossPlatformPlan(n int) (object, []any) {
	queue, selected, rows, favorites := make([]any, n), make([]any, n), make([]any, n), make([]any, n)
	for i := range n {
		num := strconv.Itoa(i)
		queue[i], selected[i] = "task"+num, "saved"+num
		rows[i] = object{"id": queue[i], "status": "COMPLETED", "track": object{"id": "old" + num, "title": "Ａ曲" + num, "artist": "歌手"}}
		favorites[i] = object{"id": selected[i], "title": "a曲" + num, "artist": "歌手"}
	}
	return object{"favorites": favorites, "plan": object{"queue": queue, "selected": selected, "remove": queue, "add": selected}}, rows
}

func TestFavoritePlanCrossPlatform(t *testing.T) {
	m, rows := crossPlatformPlan(3)
	plan := obj(m, "plan")
	plan["add"] = []any{"saved2", "saved0", "saved2"}
	first := obj(list(m, "favorites")[0])
	first["artist"] = "歌手 (Singer)"
	if got, ok := favoritePlan(m, rows).([]int); !ok || !slices.Equal(got, []int{2, 0}) {
		t.Fatal(got)
	}
	first["artist"] = "其他"
	if favoritePlan(m, rows) != nil {
		t.Fatal("不应移除同名但歌手不同的任务")
	}
	first["title"] = "a曲1"
	if favoritePlan(m, rows) != nil {
		t.Fatal("未匹配的首项不应通过")
	}
	obj(rows[0], "track")["id"] = "saved0"
	if favoritePlan(m, rows) == nil {
		t.Fatal("同编号应优先匹配")
	}
	plan["remove"] = []any{"task1", "task2"}
	if favoritePlan(m, rows) != nil {
		t.Fatal("保留的任务不应重复加入")
	}
}

func TestArtistMatchingBoundaries(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{" feat ", " feat ", false}, {"！！！", "！！！", false}, {"歌手Ａ", "歌手a", true},
		{"甲（Alice）／乙", "乙 feat. Alice", true}, {"甲（Alice）／甲", "甲+Alice", true},
		{"甲、乙", "甲、丙", false}, {"甲、甲", "甲", true}, {"甲 (现场)", "甲", false},
	} {
		if SameArtists(tc.a, tc.b) != tc.want || SameArtists(tc.b, tc.a) != tc.want {
			t.Fatal(tc)
		}
	}
}

func BenchmarkFavoritePlanCrossPlatform(b *testing.B) {
	m, rows := crossPlatformPlan(300)
	for b.Loop() {
		if len(favoritePlan(m, rows).([]int)) != len(rows) {
			b.Fatal("计划不完整")
		}
	}
}

func BenchmarkArtistMatch(b *testing.B) {
	for _, pair := range [][2]string{{"歌手", "歌手"}, {"歌手 (Singer)", "Singer"}, {"甲、乙、丙", "丙/乙/甲"}} {
		b.Run(pair[0], func(b *testing.B) {
			for b.Loop() {
				if !SameArtists(pair[0], pair[1]) {
					b.Fatal(pair)
				}
			}
		})
	}
}
