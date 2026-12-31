package main

import (
	"encoding/json"
	"fmt"
	"muses/mygo-client/internal/contract"
	"sort"
	"strings"
	"sync"
)

// 页面和后台服务可能先后完成解析，只有当前曲目的真实逐字歌词优先。
type overlayDocument struct {
	SongID, Title, Artist string
	Raw, Format           string
	Lines                 []lyricLine
}

type notificationLine struct {
	TimeMS int64
	Text   string
}

type notificationTimeline []notificationLine

// 通知和车机只显示行文本，直接解码为时间轴，跳过译文、音节和注音。
func decodeNotificationSnapshot(data []byte) (notificationTimeline, error) {
	var snapshot struct {
		Raw, Format string
		Document    struct {
			Lines notificationTimeline
		}
	}
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return nil, err
	}
	if snapshot.Raw == "" {
		return snapshot.Document.Lines, nil
	}
	parsed := storedLyrics(snapshot.Raw, strings.ToLower(snapshot.Format))
	lines := make(notificationTimeline, len(parsed))
	for i, line := range parsed {
		lines[i] = notificationLine{TimeMS: line.MS, Text: line.Text}
	}
	return lines, nil
}

func decodeOverlaySnapshot(data []byte) (overlayDocument, error) {
	var snapshot struct {
		SongID, Title, Artist, Format string
		Raw                           *string
		Document                      struct {
			Lines []struct {
				TimeMS            int64
				Text, Translation string
				TimingKind        contract.LyricTimingKind
				Syllables         []lyricWord
			}
		}
	}
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return overlayDocument{}, err
	}
	doc := overlayDocument{SongID: snapshot.SongID, Title: snapshot.Title, Artist: snapshot.Artist, Format: snapshot.Format}
	if snapshot.Raw != nil {
		doc.Raw = *snapshot.Raw
		return doc, nil
	}
	doc.Lines = make([]lyricLine, len(snapshot.Document.Lines))
	for i, line := range snapshot.Document.Lines {
		doc.Lines[i] = lyricLine{MS: line.TimeMS, Text: line.Text, Translation: line.Translation}
		// Kotlin 默认省略 Precise。行级推算的音节不能参与逐字进度。
		if line.TimingKind == "" || line.TimingKind == contract.LyricTimingKindPrecise {
			doc.Lines[i].Syllables = line.Syllables
		}
	}
	return doc, nil
}

func (d overlayDocument) precise() bool {
	for _, line := range d.Lines {
		if len(line.Syllables) > 0 {
			return true
		}
	}
	return false
}

func chooseOverlayDocument(id string, page, service overlayDocument) overlayDocument {
	if service.SongID == id && service.Raw != "" {
		service.Lines = storedLyrics(service.Raw, strings.ToLower(service.Format))
		service.Raw = ""
	}
	if service.SongID != id {
		service = overlayDocument{SongID: id}
	}
	if page.SongID != id || len(page.Lines) == 0 || service.precise() && !page.precise() {
		return service
	}
	return page
}

// 文档只在切歌或歌词更新时传递。进度采样不重新排版，暂停和回退直接使用播放器时间。
type overlayTimeline struct {
	mu                                   sync.Mutex
	doc                                  overlayDocument
	line                                 int
	playing, translation                 bool
	position, sampled, started, revision int64
}

func (t *overlayTimeline) tick(position, now int64, playing, translation bool) int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	index := t.doc.indexAt(position)
	if t.revision == 0 || t.line != index || t.translation != translation || t.playing != playing {
		if t.revision == 0 || t.line != index || t.translation != translation {
			t.started = now
		}
		t.revision++
	}
	t.line, t.position, t.sampled, t.playing, t.translation = index, position, now, playing, translation
	return t.revision
}

func (t *overlayTimeline) apply(spec *overlaySpec) {
	t.mu.Lock()
	defer t.mu.Unlock()
	spec.Title = t.doc.Title
	spec.Playing = t.playing
	spec.Words = nil
	spec.Secondary = ""
	if t.line >= 0 && t.line < len(t.doc.Lines) {
		line := t.doc.Lines[t.line]
		if strings.TrimSpace(line.Text) != "" {
			spec.Primary = line.Text
			spec.Words = line.Syllables
			if t.translation && strings.TrimSpace(line.Translation) != "" {
				spec.Secondary = line.Translation
			}
			return
		}
	}
	spec.Primary = t.doc.Title
	if strings.TrimSpace(spec.Primary) == "" {
		spec.Primary = "Muses"
	}
	if strings.TrimSpace(t.doc.Artist) != "" {
		spec.Secondary = t.doc.Artist
	}
}

func (t *overlayTimeline) clock(now int64) (int64, int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	pos := t.position
	if t.playing {
		pos += max(0, now-t.sampled)
	}
	return pos, max(0, now-t.started)
}

func (d overlayDocument) indexAt(position int64) int {
	return sort.Search(len(d.Lines), func(i int) bool { return d.Lines[i].MS > position }) - 1
}

func (lines notificationTimeline) lineText(position int64) string {
	i := sort.Search(len(lines), func(i int) bool { return lines[i].TimeMS > position })
	if i == 0 {
		return ""
	}
	return strings.TrimSpace(lines[i-1].Text)
}

// 车机全文使用标准行级 LRC，原有本地歌词由宿主原样传递。
func (lines notificationTimeline) sessionLRC() string {
	var text strings.Builder
	for _, line := range lines {
		ms := line.TimeMS
		if ms < 0 {
			continue
		}
		if text.Len() > 0 {
			text.WriteByte('\n')
		}
		fmt.Fprintf(&text, "[%02d:%02d.%03d]%s", ms/60000, ms/1000%60, ms%1000, line.Text)
	}
	return text.String()
}
