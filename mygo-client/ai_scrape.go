package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type matchFields struct {
	Title  string `json:"title"`
	Artist string `json:"artist"`
	Album  string `json:"album"`
}
type matchText struct {
	matchFields
	ID        string  `json:"id"`
	Source    string  `json:"source"`
	Duration  float64 `json:"durationSec,omitempty"`
	Recording string  `json:"recordingId,omitempty"`
	Release   string  `json:"releaseId,omitempty"`
	Version   string  `json:"versionInfo,omitempty"`
}
type matchLyric struct {
	ID      string `json:"id"`
	Source  string `json:"source"`
	Format  string `json:"format"`
	Excerpt string `json:"excerpt"`
}
type matchInput struct {
	Seq      int `json:"seq,omitempty"`
	Original struct {
		matchFields
		Duration     float64 `json:"durationSec"`
		TitleSource  string  `json:"titleSource"`
		ArtistSource string  `json:"artistSource"`
		AlbumSource  string  `json:"albumSource"`
		Lyrics       string  `json:"lyricsExcerpt"`
	} `json:"original"`
	Search matchFields  `json:"search"`
	Text   []matchText  `json:"textCandidates"`
	Lyrics []matchLyric `json:"lyricsCandidates"`
}

func (in matchInput) prompt() (string, error) {
	in.Seq = 0
	in.Text = in.Text[:min(12, len(in.Text))]
	in.Lyrics = in.Lyrics[:min(12, len(in.Lyrics))]
	for i := range in.Text {
		in.Text[i].ID = fmt.Sprintf("text-%d", i)
	}
	for i := range in.Lyrics {
		in.Lyrics[i].ID = fmt.Sprintf("lyrics-%d", i)
	}
	raw, err := json.Marshal(in)
	return string(raw), err
}

type matchChoice struct{ CandidateID, Confidence, Reason any }

func (c *matchChoice) selectIndex(key string, size int, usable func(int) bool) (*int, string) {
	if size == 0 {
		return nil, "没有可比较的候选，保留原选择"
	}
	if c == nil {
		return nil, "AI 未判断这一项，保留原选择"
	}
	reason, _ := c.Reason.(string)
	runes := []rune(strings.TrimSpace(reason))
	if len(runes) == 0 {
		return nil, "AI 未提供判断依据，保留原选择"
	}
	reason = string(runes[:min(300, len(runes))])
	if c.Confidence != "high" {
		return nil, reason + "（保留原选择）"
	}
	for i := 0; i < min(12, size); i++ {
		if c.CandidateID == fmt.Sprintf("%s-%d", key, i) {
			if !usable(i) {
				return nil, "AI 推荐的候选没有可用内容，保留原选择"
			}
			return &i, reason
		}
	}
	return nil, "AI 返回的候选无效，保留原选择"
}

func (in matchInput) parse(content string) (singleReviewAI, error) {
	content = strings.TrimSpace(content)
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	var reply struct{ Text, Lyrics *matchChoice }
	var out singleReviewAI
	if json.Unmarshal([]byte(content), &reply) != nil || reply.Text == nil && reply.Lyrics == nil {
		return out, errors.New("AI 未返回有效判断，原选择已保留")
	}
	out.TextIndex, out.TextReason = reply.Text.selectIndex("text", len(in.Text), func(i int) bool {
		t := in.Text[i]
		return strings.TrimSpace(t.Title+t.Artist+t.Album) != ""
	})
	out.LyricsIndex, out.LyricsReason = reply.Lyrics.selectIndex("lyrics", len(in.Lyrics), func(i int) bool { return strings.TrimSpace(in.Lyrics[i].Excerpt) != "" })
	return out, nil
}

func (in matchInput) resolve(ctx context.Context) (singleReviewAI, error) {
	cfg, err := aiConfigured(ctx)
	if err != nil {
		return singleReviewAI{}, err
	}
	prompt, err := in.prompt()
	if err != nil {
		return singleReviewAI{}, err
	}
	content, err := aiComplete(ctx, cfg, scrapeSystem, prompt, 0.1)
	if err != nil {
		return singleReviewAI{}, err
	}
	return in.parse(content)
}

func (in matchInput) result(ctx context.Context) map[string]any {
	choice, err := in.resolve(ctx)
	if err != nil {
		return map[string]any{"seq": in.Seq, "error": err.Error()}
	}
	return map[string]any{"seq": in.Seq, "textIndex": choice.TextIndex, "lyricsIndex": choice.LyricsIndex, "textReason": choice.TextReason, "lyricsReason": choice.LyricsReason}
}
