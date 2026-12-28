package metadata

import "testing"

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
		local              bool
	}{
		{" https://a ", "https://a", 1, false}, {"https://a", "file:///c:/a", 2, true}, {"file:///c:/a", "https://b", 1, false}, {"", "", 0, false},
	} {
		v := step(t, "downloadControl", object{"cmd": "art", "resolved": tc.resolved, "original": tc.original})
		if len(list(v, "urls")) != tc.count || get(v, "local") != tc.local {
			t.Fatal(v)
		}
	}
}
