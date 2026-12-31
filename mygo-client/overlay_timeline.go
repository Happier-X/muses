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

// 直接读取宿主快照，只保留悬浮窗和通知使用的字段，避免整份歌词跨桥往返。
func decodeOverlaySnapshot(data []byte) (overlayDocument, error) {
	var snapshot struct {
		SongID, Raw           *string
		Title, Artist, Format string
		Document              struct {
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
	doc := overlayDocument{Title: snapshot.Title, Artist: snapshot.Artist, Format: snapshot.Format}
	if snapshot.SongID != nil {
		doc.SongID = *snapshot.SongID
	}
	if snapshot.Raw != nil {
		doc.Raw = *snapshot.Raw
		return doc, nil
	}
	doc.Lines = make([]lyricLine, len(snapshot.Document.Lines))
	for i, line := range snapshot.Document.Lines {
		doc.Lines[i] = lyricLine{MS: line.TimeMS, Text: line.Text}
		// 通知快照不带曲目编号，只保留行时间与正文。
		if snapshot.SongID != nil {
			doc.Lines[i].Translation = line.Translation
			// Kotlin 默认省略 Precise。行级推算的音节不能参与逐字进度。
			if line.TimingKind == "" || line.TimingKind == contract.LyricTimingKindPrecise {
				doc.Lines[i].Syllables = line.Syllables
			}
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

// 车机全文使用标准行级 LRC，原有本地歌词由宿主原样传递。
func (d overlayDocument) sessionLRC() string {
	var text strings.Builder
	for _, line := range d.Lines {
		ms := line.MS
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
