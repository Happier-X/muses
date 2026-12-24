package lyric

import (
	"encoding/json"
	"testing"
)

func TestAnnotationTiming(t *testing.T) {
	r := request{Format: "yrc", Raw: "[2000,500](2000,500,0)你\n[4000,500](4000,500,0)好", Romanization: "[4000,500](4000,500,0)ni\n[6000,500](6000,500,0)hao"}
	lines := r.parse()
	if len(lines) != 2 || lines[0].Romanization != "ni" || len(lines[1].RomanizationSyllables) != 1 || lines[1].RomanizationSyllables[0].StartTimeMS != 4000 {
		t.Fatal(lines)
	}
	r.Format = "qrc"
	r.Translation = "[00:12.00]甲\n[00:14.00]乙"
	if lines = r.parse(); lines[0].Translation != "甲" || lines[1].Translation != "乙" {
		t.Fatal(lines)
	}
}

func TestDispatchDocument(t *testing.T) {
	raw := request{Format: "lx", Words: "[00:08.00]<0,200>你<100,50>好", Translation: "[00:08.00]Hello"}
	data, _ := json.Marshal(raw)
	var result struct {
		Source, Quality string
		Lines           []struct {
			TimeMs            int64
			Text, Translation string
			Syllables         []Word
		}
	}
	if err := json.Unmarshal(Dispatch(data), &result); err != nil {
		t.Fatal(err)
	}
	if result.Source != "LxMusic" || result.Quality != "WordSynchronized" || len(result.Lines) != 1 {
		t.Fatal(result)
	}
	l := result.Lines[0]
	if l.TimeMs != 8000 || l.Text != "你好" || l.Translation != "Hello" || len(l.Syllables) != 2 || l.Syllables[1].StartTimeMS != 8200 {
		t.Fatal(l)
	}
}

func TestPreviewRejectsMarkup(t *testing.T) {
	for _, raw := range []string{"<!DOCTYPE tt><tt/>", "<tt><p>[00:01]内容</p></tt>", "<QrcInfos>[00:01]内容</QrcInfos>"} {
		if got := preview(raw, "ttml"); got["text"] != nil || got["kind"] != "格式待核对" {
			t.Fatal(got)
		}
	}
}
