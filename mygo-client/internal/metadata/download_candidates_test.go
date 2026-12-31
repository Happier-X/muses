package metadata

import "testing"

func TestDownloadMetadataSources(t *testing.T) {
	raw := object{"lxlyric": "[00:01.00]<0,250>测<250,250>试", "tlyric": "[00:01.00]译文"}
	plan := step(t, "downloadMeta", object{"cmd": "script", "raw": raw})
	if get(plan, "match") != false || val(plan, "lyrics") != "[00:01.00]测试\n[00:01.00]译文" {
		t.Fatal(plan)
	}
	plain := step(t, "downloadMeta", object{"cmd": "script", "raw": object{"lyric": "[00:02]逐行"}})
	if get(plain, "match") != true || val(plain, "lyrics") != "[00:02.00]逐行" {
		t.Fatal(plain)
	}
	q := object{"cmd": "finish", "track": object{"title": "歌名", "reference": "muslx://wy/e30", "lyrics": "原歌词", "coverUri": "file:///cover"}, "ref": object{"platform": "wy", "musicInfoJson": "{}"}}
	v := step(t, "downloadMeta", q)
	if val(v, "tags", "lyrics") != "原歌词" || get(v, "art", "local") != "file:///cover" || get(v, "hasLyrics") != true {
		t.Fatal(v)
	}
	q["ref"] = object{"platform": "tx", "musicInfoJson": "{}"}
	if v = step(t, "downloadMeta", q); get(v, "tags", "lyrics") != nil || len(list(v, "art", "urls")) != 0 {
		t.Fatal("切换音源复用了旧标签", v)
	}
	q["script"] = get(plain, "lyrics")
	q["resolved"] = "https://example.org/cover"
	if v = step(t, "downloadMeta", q); val(v, "tags", "lyrics") != "[00:02.00]逐行" || len(list(v, "art", "urls")) != 1 {
		t.Fatal(v)
	}
	q["lines"] = []object{{"timeMs": 3000, "text": "匹配"}}
	if v = step(t, "downloadMeta", q); val(v, "tags", "lyrics") != "[00:03.00]匹配" {
		t.Fatal(v)
	}
}

func TestDownloadLyricCandidates(t *testing.T) {
	for _, timed := range []bool{true, false} {
		for _, tc := range []struct {
			ms   int
			line string
			ok   bool
		}{{1001, "示例", true}, {-1, "忽略", false}, {0, "  ", false}} {
			v := step(t, "downloadMeta", object{"cmd": "lyrics", "timed": timed, "lines": []object{{"timeMs": tc.ms, "text": tc.line}}})
			if get(v, "match") != (!timed || !tc.ok) || (val(v, "lyrics") == "[00:01.00]示例") != tc.ok {
				t.Fatal(v)
			}
		}
	}
}
func TestDownloadArtCandidates(t *testing.T) {
	for _, tc := range []struct {
		resolved, original string
		count              int
		local              string
	}{
		{" https://a ", "https://a", 1, ""},
		{"https://a", "file:///c:/a", 1, "file:///c:/a"},
		{"file:///c:/a", "https://b", 1, ""},
		{"file:///c:/a", "", 0, ""},
		{"", "", 0, ""},
	} {
		v := step(t, "downloadControl", object{"cmd": "art", "resolved": tc.resolved, "original": tc.original})
		if len(list(v, "urls")) != tc.count || val(v, "local") != tc.local {
			t.Fatal(v)
		}
	}
}
