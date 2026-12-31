package lyric

import "testing"

func TestStoredWordTextAndTiming(t *testing.T) {
	for _, lines := range [][]Line{
		Parse("[1000,300]<0,100,0> 星 <100,200,0>🌟", "krc"),
		Parse("[1000,300](1000,100,0) 星 (1100,200,0)🌟", "yrc"),
		lxLines("", "[00:01]<0,100> 星 <100,200>🌟", false),
	} {
		if len(lines) != 1 || lines[0].Text != "星 🌟" || len(lines[0].Syllables) != 2 {
			t.Fatal(lines)
		}
		words := lines[0].Syllables
		if words[0].Text != " 星 " || words[1].Text != "🌟" || words[0].StartTimeMS != 1000 || words[1].EndTimeMS != 1300 {
			t.Fatal(words)
		}
	}
	lines := Parse("[1000,300]<0,100,0>甲\r\n[bg:1000,300]<0,100,0>乙", "krc")
	if len(lines) != 1 || len(lines[0].Accompaniment) != 1 || lines[0].Accompaniment[0].Text != "乙" {
		t.Fatal(lines)
	}
	lines = Parse("[00:01]A\n[00:01]甲\n[00:02]B\n[00:02]乙", "lrc")
	if len(lines) != 2 || lines[0].Translation != "甲" || lines[1].Translation != "乙" || Parse("无时间戳", "krc") != nil {
		t.Fatal(lines)
	}
}
