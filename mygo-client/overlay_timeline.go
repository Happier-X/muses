package main

import (
	"encoding/json"
	"muses/mygo-client/internal/contract"
	mediaplan "muses/mygo-client/internal/metadata"
	"sort"
	"strconv"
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
	// 播放页的逐字文档始终优先，无需再解析后台保存的歌词原文。
	if page.SongID == id && page.precise() {
		return page
	}
	if service.SongID == id && service.Raw != "" {
		service.Lines = storedLyrics(service.Raw, strings.ToLower(service.Format))
		service.Raw = ""
	}
	if service.SongID != id {
		service = overlayDocument{SongID: id}
	}
	if page.SongID != id || len(page.Lines) == 0 || service.precise() {
		return service
	}
	return page
}

// 文档只在切歌或歌词更新时传递。进度采样不重新排版，暂停和回退直接使用播放器时间。
type overlayTimeline struct {
	mu                                   sync.Mutex
	doc                                  overlayDocument
	layout                               contract.OverlayInput
	line                                 int
	playing, translation                 bool
	position, sampled, started, revision int64
}

// now 为负时只更新样式。正返回值是待排版版本，零表示复用，负值只重绘暂停帧。
func (t *overlayTimeline) update(position, now int64, playing, translation bool, installedWidth int, layout contract.OverlayInput) int64 {
	layout.Width = int32(mediaplan.OverlayWidth(int(layout.Width), float32(layout.Density)))
	t.mu.Lock()
	defer t.mu.Unlock()
	changed := t.revision == 0
	if now >= 0 {
		index := t.doc.indexAt(position)
		if changed || t.line != index || t.translation != translation {
			t.started = now
			changed = true
		}
		changed = changed || t.playing != playing
		t.line, t.position, t.sampled, t.playing, t.translation = index, position, now, playing, translation
		if !changed && installedWidth == int(layout.Width) {
			if !playing {
				return -1
			}
			return 0
		}
	}
	if !changed && t.layout == layout {
		return 0
	}
	t.layout = layout
	t.revision++
	return t.revision
}

// 排版线程只接收版本号，持锁复制快照后再进行耗时的文字布局。
func (t *overlayTimeline) frameSpec(revision int64) (overlaySpec, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if revision != t.revision || revision <= 0 {
		return overlaySpec{}, false
	}
	l := t.layout
	spec := overlaySpec{
		Width: int(l.Width), Size: int(l.Size), Density: float32(l.Density), Scaled: float32(l.Scaled),
		Color: uint32(l.Color), Accent: uint32(l.Accent), Controls: l.Controls, Editing: l.Editing,
		Title: t.doc.Title, Playing: t.playing,
	}
	if t.line >= 0 && t.line < len(t.doc.Lines) {
		line := t.doc.Lines[t.line]
		if strings.TrimSpace(line.Text) != "" {
			spec.Primary = line.Text
			spec.Words = line.Syllables
			if t.translation && strings.TrimSpace(line.Translation) != "" {
				spec.Secondary = line.Translation
			}
			return spec, true
		}
	}
	spec.Primary = t.doc.Title
	if strings.TrimSpace(spec.Primary) == "" {
		spec.Primary = "Muses"
	}
	if strings.TrimSpace(t.doc.Artist) != "" {
		spec.Secondary = t.doc.Artist
	}
	return spec, true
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

// 每次采样只返回当前会话内的行号。前奏和空白行都清空车机行文本。
func (lines notificationTimeline) lineIndex(position int64) int {
	i := sort.Search(len(lines), func(i int) bool { return lines[i].TimeMS > position }) - 1
	if lines.lineText(i) == "" {
		return -1
	}
	return i
}

func (lines notificationTimeline) lineText(index int) string {
	if index < 0 || index >= len(lines) {
		return ""
	}
	return strings.TrimSpace(lines[index].Text)
}

// 车机全文使用标准行级 LRC，原有本地歌词由宿主原样传递。
func (lines notificationTimeline) sessionLRC() []byte {
	// 为时间戳、换行和原文预留空间，直接把结果交给 JNI。
	size := 0
	for _, line := range lines {
		if line.TimeMS >= 0 {
			size += 12 + len(line.Text)
		}
	}
	text := make([]byte, 0, size)
	for _, line := range lines {
		ms := line.TimeMS
		if ms < 0 {
			continue
		}
		if len(text) > 0 {
			text = append(text, '\n')
		}
		text = append(text, '[')
		if ms < 10*60000 {
			text = append(text, '0')
		}
		text = strconv.AppendInt(text, ms/60000, 10)
		sec := ms / 1000 % 60
		text = append(text, ':', '0'+byte(sec/10), '0'+byte(sec%10), '.',
			'0'+byte(ms/100%10), '0'+byte(ms/10%10), '0'+byte(ms%10), ']')
		text = append(text, line.Text...)
	}
	return text
}
