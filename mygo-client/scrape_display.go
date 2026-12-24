package main

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
)

var reviewSourceLabels = map[string]string{
	"": "未知来源", "all": "全部来源", "amll": "AMLL DB", "lrclib": "LRCLIB", "wy": "网易云", "tx": "QQ 音乐", "qrc": "QQ 音乐",
	"kg": "酷狗", "kw": "酷我", "mg": "咪咕", "itunes": "iTunes", "musicbrainz": "MusicBrainz", "lrcapi": "LrcApi", "gdstudio": "GD 音乐台",
}

func scrapeSourceLabel(key string) string {
	if label, ok := reviewSourceLabels[strings.ToLower(strings.TrimSpace(key))]; ok {
		return label
	}
	return key
}

func metadataSourceLabel(key string) string {
	if key == "lrcapi" {
		return "LrcApi（仅封面）"
	}
	return scrapeSourceLabel(key)
}

func reviewOptions(keys []string, label func(string) string) []reviewSourceOption {
	options := make([]reviewSourceOption, 0, len(keys))
	for _, k := range keys {
		options = append(options, reviewSourceOption{k, label(k)})
	}
	return options
}

type scrapeSourceFailure struct {
	Source, Reason string
	HTTPStatus     int
}

func describeScrapeFailures(failed []string, details []scrapeSourceFailure) []string {
	type reason struct {
		text   string
		status int
	}
	var order []reason
	groups := map[reason][]string{}
	known := map[string]bool{}
	for _, failure := range details {
		known[failure.Source] = true
		key := reason{failure.Reason, failure.HTTPStatus}
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		name := scrapeSourceLabel(failure.Source)
		if !slices.Contains(groups[key], name) {
			groups[key] = append(groups[key], name)
		}
	}
	var lines []string
	for _, key := range order {
		line := strings.Join(groups[key], "、") + "：" + key.text
		if key.status > 0 {
			line += fmt.Sprintf("（HTTP %d）", key.status)
		}
		lines = append(lines, line)
	}
	var unknown []string
	for _, source := range failed {
		if !known[source] {
			known[source] = true
			unknown = append(unknown, scrapeSourceLabel(source))
		}
	}
	if len(unknown) > 0 {
		lines = append(lines, strings.Join(unknown, "、")+"：请求失败，请稍后重试")
	}
	return lines
}

func (s *singleReviewState) UnmarshalJSON(raw []byte) error {
	type fields singleReviewState
	var wire struct {
		fields
		MetadataKeys, LyricsKeys                                                 []string
		CandidateMetadata, CandidateLyrics, DiagnosticMetadata, DiagnosticLyrics string
		FailedSources                                                            []string
		Failures                                                                 []scrapeSourceFailure
		CoverSkipped                                                             bool
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return err
	}
	*s = singleReviewState(wire.fields)
	if wire.MetadataKeys != nil {
		s.MetadataOptions = reviewOptions(wire.MetadataKeys, metadataSourceLabel)
		s.LyricsOptions = reviewOptions(wire.LyricsKeys, scrapeSourceLabel)
		s.MetadataLabel = metadataSourceLabel(s.MetadataSource)
		s.LyricsLabel = scrapeSourceLabel(s.LyricsSource)
		if wire.CandidateMetadata != "" {
			s.CandidateSources = "歌曲信息与封面 · " + metadataSourceLabel(wire.CandidateMetadata) + "；歌词 · " + scrapeSourceLabel(wire.CandidateLyrics) + " + AMLL"
		}
		if wire.DiagnosticMetadata != "" {
			s.Diagnostics.Sources = metadataSourceLabel(wire.DiagnosticMetadata) + " / " + scrapeSourceLabel(wire.DiagnosticLyrics)
		}
		s.FailedSourceCount = len(wire.FailedSources)
		s.SourceFailures = describeScrapeFailures(wire.FailedSources, wire.Failures)
		if s.Stage == "empty" && len(s.SourceFailures) > 0 {
			s.Error = strings.Join(s.SourceFailures, "\n")
		}
		s.TextGroups = groupTextCandidates(s.Text)
		for i := range s.Text {
			hit := &s.Text[i]
			hit.Source = scrapeSourceLabel(hit.Source)
			if hit.DurationSec > 0 && hit.DurationSec <= 86400 {
				seconds := int(math.RoundToEven(hit.DurationSec))
				hit.DurationLabel = fmt.Sprintf("时长 %d:%02d", seconds/60, seconds%60)
			}
		}
		for i, item := range s.FieldSources {
			if item.Source != "" {
				s.FieldSources[i].Source = scrapeSourceLabel(item.Source)
			}
		}
		for i, item := range s.Covers {
			s.Covers[i].Source = scrapeSourceLabel(item.Source)
		}
		for i, item := range s.Lyrics {
			s.Lyrics[i].Source = scrapeSourceLabel(item.Source)
		}
		for i, item := range s.Diagnostics.Rows {
			s.Diagnostics.Rows[i].Source = scrapeSourceLabel(item.Source)
		}
	}
	if s.Stage == "success" && s.Message == "" {
		s.Message = "文件标签已保存，曲库已更新"
		if wire.CoverSkipped {
			s.Message = "文字标签已保存，封面未写入文件，可稍后重新刮削封面"
		}
	}
	return nil
}

func (s *scrapeSnapshot) UnmarshalJSON(raw []byte) error {
	type fields scrapeSnapshot
	var data fields
	if err := json.Unmarshal(raw, &data); err != nil {
		return err
	}
	*s = scrapeSnapshot(data)
	if u := s.PendingUndo; u != nil && u.Summary == "" {
		u.Summary = fmt.Sprintf("上次写回 %d 首可恢复标签", u.SongCount)
		if u.UnconfirmedCount > 0 {
			u.Summary = fmt.Sprintf("上次写回 %d 首可恢复，其中 %d 首写入状态未确认，恢复前请先核对文件", u.SongCount, u.UnconfirmedCount)
		}
	}
	if s.Stage != "result" || s.Summary != "" {
		return nil
	}
	var success, partial, failed, skipped int
	for i := range s.Results {
		row := &s.Results[i]
		switch row.Status {
		case "success":
			success++
			row.Detail = ""
			if row.CoverSkipped {
				skipped++
				row.Detail = "封面未写入文件，文字信息已保存，可稍后重新刮削封面"
			}
			continue
		case "file-failed":
			partial++
		default:
			failed++
		}
		if row.Detail == "" {
			row.Detail = "请检查文件写入权限或网络连接"
		}
	}
	s.Summary = fmt.Sprintf("成功 %d · 文件未保存 %d · 失败 %d", success, partial, failed)
	if skipped > 0 {
		s.Summary += fmt.Sprintf("\n其中 %d 首封面未写入文件，文字信息已保存，可稍后重新刮削封面", skipped)
	}
	return nil
}
