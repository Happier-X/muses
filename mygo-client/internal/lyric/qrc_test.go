package lyric

import "testing"

func TestQrcDecode(t *testing.T) {
	cipher := "a6e0d4c95b8eeb9d9c3df309f31af834cdcc30ca50c381e5711a47805ffd3ce611fcc9ba2e50e2f3885376bcdb9bbf8ca9137e33146afa0b"
	want := "[0,500](0,500,0)Hello World\n[1000,800](1000,800,0)Second line"
	got := qrcDecryptToPlain(cipher)
	if got == nil || *got != want {
		t.Fatal(got)
	}
	for _, bad := range []string{"", "xyz", "abc", "aabbcc", "0000000000000000"} {
		if qrcDecryptToPlain(bad) != nil { t.Fatal(bad) }
	}
	if !qrcLooksLikeBracket("[0,500](0,500,0)Hi") || !qrcLooksLikeBracket("{\"x\":1}\n[10,20](10,20,0)Hi") ||
		qrcLooksLikeBracket("[00:01.00]plain lrc") || qrcLooksLikeBracket("") {
		t.Fatal("bracket detection")
	}
	xml := "<QrcInfos><QrcHeadInfo LyricContent=\"[0,100](0,100,0)&quot;Hi&quot;&#10;next\"/></QrcInfos>"
	if got := qrcExtractContent(xml); got != "[0,100](0,100,0)\"Hi\"\nnext" { t.Fatal(got) }
}

