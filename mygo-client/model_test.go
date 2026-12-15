package main

import "testing"

func TestSearch(t *testing.T) {
	songs := []song{{ID: "a", Title: "晴天", Artist: "A+B", Album: "雨 & 风"}, {ID: "b", Title: "夜"}}
	for _, q := range []string{"晴", " a+b ", "& 风"} {
		if got := filter(songs, q); len(got) != 1 || got[0].ID != "a" {
			t.Fatalf("%q: %v", q, got)
		}
	}
	if len(filter(songs, " ")) != 2 || len(filter(songs, "雪")) != 0 {
		t.Fatal("空查询或无匹配结果错误")
	}
}
