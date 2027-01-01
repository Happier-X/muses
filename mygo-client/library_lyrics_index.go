package main

import (
	"context"
	"strings"
	"sync/atomic"
)

// 只复用正文，不缓存曲目、排序或匹配结果。每次仍以数据库快照为准，
// 同一首歌换词或另一首歌使用相同歌词时都以完整原文判定是否可复用。
type lyricSearchText struct{ plain, lower string }
type lyricSearchTexts map[string]lyricSearchText

const (
	lyricIndexBytes   = 8 << 20
	lyricIndexEntries = 8192
	lyricIndexMaxSong = 128 << 10
)

var lastLyricTexts atomic.Pointer[lyricSearchTexts]

func clearLyricSearchIndex() {
	// 换一个空快照，防止正在运行的旧查询在内存告警后重新填满缓存。
	lastLyricTexts.Store(new(lyricSearchTexts))
}

// 上一次完整查询的索引只读。新索引随当前结果逐项重用，自动淘汰已删除的歌词，
// 大曲库超出预算后使用逐行匹配，避免每轮顺序扫描挤掉全部旧条目。
type lyricSearchIndex struct {
	snapshot          *lyricSearchTexts
	previous, current lyricSearchTexts
	remaining         int
}

func newLyricSearchIndex() lyricSearchIndex {
	var previous lyricSearchTexts
	snapshot := lastLyricTexts.Load()
	if snapshot != nil {
		previous = *snapshot
	}
	return lyricSearchIndex{snapshot, previous, make(lyricSearchTexts, len(previous)), lyricIndexBytes}
}

func (idx *lyricSearchIndex) publish() {
	current := idx.current
	lastLyricTexts.CompareAndSwap(idx.snapshot, &current)
}

func (idx *lyricSearchIndex) match(ctx context.Context, q lyricQuery, raw string) (lyricSnippet, bool) {
	if ctx.Err() != nil || q.text == "" {
		return lyricSnippet{}, false
	}
	if len(raw) > lyricIndexMaxSong {
		return q.match(ctx, raw)
	}
	if text, ok := idx.current[raw]; ok {
		return text.match(q)
	}
	if len(raw) > idx.remaining || len(idx.current) >= lyricIndexEntries {
		return q.match(ctx, raw)
	}
	text, ok := idx.previous[raw]
	if !ok {
		var b strings.Builder
		b.Grow(len(raw) / 2)
		for line := range lyricSearchLines(ctx, raw) {
			b.WriteString(line)
			b.WriteByte('\n')
		}
		if ctx.Err() != nil {
			return lyricSnippet{}, false
		}
		text.plain = b.String()
		text.lower = strings.ToLower(text.plain)
	}
	if size := len(raw) + len(text.plain) + len(text.lower); size <= idx.remaining {
		idx.current[raw] = text
		idx.remaining -= size
	}
	return text.match(q)
}

func (text lyricSearchText) match(q lyricQuery) (lyricSnippet, bool) {
	pos := strings.Index(text.lower, q.text)
	if pos < 0 {
		return lyricSnippet{}, false
	}
	// 关键词归一化后不含换行。按行号在原文中定位，大小写折叠可能改变前文的字节数。
	prefix := text.lower[:pos]
	plain := text.plain
	for range strings.Count(prefix, "\n") {
		_, plain, _ = strings.Cut(plain, "\n")
	}
	line, _, _ := strings.Cut(plain, "\n")
	return q.snippet(line, prefix[strings.LastIndexByte(prefix, '\n')+1:]), true
}
