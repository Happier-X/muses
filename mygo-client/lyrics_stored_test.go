package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestStoredWordDocuments(t *testing.T) {
	for _, tc := range []struct {
		format, text string
		start        int64
	}{
		{"krc", "[1000,600]<0,200,0>甲<200,400,0>乙", 1000},
		{"qrc", `<Lyric LyricContent="[1000,600](0,200)甲(200,400)乙"/>`, 1000},
		{"yrc", "[1000,600](1000,200,0)甲(1200,400,0)乙", 1000},
		{"", "(1000,200,0)甲(1200,400,0)乙", 1000},
		{"lrc", "[1000,600]<0,200,0>甲<200,400,0>乙", 1000},
	} {
		lines := storedLyrics(tc.text, tc.format)
		if len(lines) != 1 || lines[0].Text != "甲乙" || lines[0].MS != tc.start || lines[0].DurationMS != 600 || len(lines[0].Syllables) != 2 || lines[0].Syllables[1].StartTimeMS != 1200 || lines[0].Syllables[1].EndTimeMS != 1600 {
			t.Fatalf("%s: %+v", tc.format, lines)
		}
		doc := chooseOverlayDocument("s", overlayDocument{}, overlayDocument{SongID: "s", Raw: tc.text, Format: tc.format})
		if !reflect.DeepEqual(doc.Lines, lines) || doc.Raw != "" {
			t.Fatal(doc)
		}
	}
}

func TestStoredAccompaniment(t *testing.T) {
	lines := storedLyrics(`<Lyric LyricContent="[1000,600](1000,300,0)甲&amp;乙&#10;[bg:1100,200](0,200)和&#10;[2000,50]丙"/>`, "qrc")
	if len(lines) != 2 || lines[0].Text != "甲&乙" || len(lines[0].Accompaniment) != 1 || lines[0].Accompaniment[0].Syllables[0].StartTimeMS != 1100 {
		t.Fatal(lines)
	}
}

const sampleTTML = `<tt xmlns="http://www.w3.org/ns/ttml" xmlns:ttm="urn:meta" xmlns:tts="urn:style" xmlns:itunes="urn:key">
<head>
<ttm:agent xml:id="a"/><ttm:agent xml:id="b"/>
<translation xml:lang="zh-Hans"><text for="L1">译文（和声）</text></translation>
<translation xml:lang="en"><text for="L1">ignored</text></translation>
<transliteration><text for="L1"><span>jia</span><span>yi</span></text></transliteration>
</head>
<body><div>
<p begin="00:02.0" end="00:03" ttm:agent="a">普通行<span ttm:role="x-translation">行内翻译</span></p>
<p begin="0:01,000" end="2s" ttm:agent="b" itunes:key="L1">
<span begin="1" end="1.25">甲</span>
<span tts:ruby="container" begin="1250ms" end="1.7"><span tts:ruby="base">乙</span><span tts:ruby="textContainer"><span tts:ruby="text">注</span></span></span>
<span ttm:role="x-bg"><span begin="1.5" end="1.8">和</span></span>
</p></div></body></tt>`

func TestStoredTTML(t *testing.T) {
	lines := storedLyrics(sampleTTML, "")
	if len(lines) != 2 || lines[1].Text != "普通行" || lines[1].Translation != "行内翻译" {
		t.Fatal(lines)
	}
	l := lines[0]
	if !l.Flipped || l.AgentID != "b" || l.Text != "甲乙" || l.MS != 1000 || l.DurationMS != 1000 || l.Romanization != "jia yi" || l.Translation != "译文" {
		t.Fatalf("%+v", l)
	}
	if len(l.RomanizationSyllables) != 2 || l.RomanizationSyllables[1].StartTimeMS != 1250 || len(l.Accompaniment) != 1 || l.Accompaniment[0].Translation != "和声" || l.Accompaniment[0].MS != 1500 {
		t.Fatal(l)
	}
	if len(l.Syllables) != 2 || len(l.Syllables[1].Ruby) != 1 || l.Syllables[1].Ruby[0].Text != "注" || l.Syllables[1].Ruby[0].EndTimeMS != 1700 {
		t.Fatal(l)
	}
}

func TestStoredTTMLInvalid(t *testing.T) {
	for _, s := range []string{"<tt>", "<tt><p begin='NaN'>错误</p></tt>", "<!DOCTYPE tt><tt><p begin='0'>错误</p></tt>", strings.Repeat("<tt>", 80) + strings.Repeat("</tt>", 80)} {
		if lines := storedLyrics(s, "ttml"); len(lines) != 0 {
			t.Fatal(lines)
		}
	}
}

func TestCatalogLyricDocument(t *testing.T) {
	data := []byte(`{"op":"parseLyrics","format":"yrc","raw":"[1000,600](1000,200,0)甲(1200,400,0)乙","translation":"[00:01]AB"}`)
	var doc lyrics
	if err := json.Unmarshal(catalogDispatch(t.Context(), data, nil), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Lines) != 1 || doc.Lines[0].MS != 1000 || doc.Lines[0].Translation != "AB" || len(doc.Lines[0].Syllables) != 2 {
		t.Fatal(doc)
	}
}
