package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	meta "muses/mygo-client/internal/metadata"
	"slices"
	"strings"
	"time"
)

var reviewPlatforms = []string{"all", "wy", "tx", "kw", "kg", "mg"}

func newDesktopMatch(r songRow) *desktopMatch {
	v := singleReviewState{Title: r.Title, Artist: r.Artist.String, Album: r.AlbumTitle.String, SongTitle: r.Title, HasCurrentCover: r.CoverURI.Valid, Stage: "review", Revision: time.Now().UnixNano(), MetadataSource: "all", LyricsSource: "all", MetadataLabel: "全部来源", LyricsLabel: "全部来源", SelectedText: -1, SelectedCover: -1, SelectedLyrics: -1, DefaultText: -1}
	v.TitleQuery, v.ArtistQuery, v.AlbumQuery = v.Title, v.Artist, v.Album
	v.ResolvedTitle, v.ResolvedArtist, v.ResolvedAlbum = v.Title, v.Artist, v.Album
	v.MetadataOptions = reviewOptions(reviewPlatforms, metadataSourceLabel)
	v.LyricsOptions = reviewOptions(reviewPlatforms, scrapeSourceLabel)
	return &desktopMatch{row: r, view: v}
}

func (m *desktopMatch) search(ctx context.Context, lookup providerLookup) error {
	return m.querySources(ctx, lookup, false)
}

func (m *desktopMatch) querySources(ctx context.Context, lookup providerLookup, diagnosticsOnly bool) error {
	ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	v := &m.view
	keyword := strings.TrimSpace(v.TitleQuery + " " + v.ArtistQuery + " " + v.AlbumQuery)
	v.Diagnostics = singleReviewDiagnostics{Query: keyword, Sources: v.MetadataLabel + " / " + v.LyricsLabel}
	if keyword == "" {
		return errors.New("请输入歌曲名")
	}
	v.Text = nil
	v.Lyrics = nil
	v.Covers = nil
	v.SelectedText = -1
	v.SelectedCover = -1
	v.SelectedLyrics = -1
	v.SourceFailures = nil
	v.AI = singleReviewAI{}
	m.lyrics = nil
	type response struct {
		page    providerPage
		err     error
		elapsed int64
	}
	var responses []chan response
	var sources []string
	for _, platform := range reviewPlatforms[1:] {
		if v.MetadataSource != "all" && v.MetadataSource != platform && v.LyricsSource != "all" && v.LyricsSource != platform {
			continue
		}
		ch := make(chan response, 1)
		responses = append(responses, ch)
		sources = append(sources, platform)
		go func() {
			start := time.Now()
			p, e := lookup(ctx, providerRequest{Platform: platform, Keyword: keyword, Page: 1, PageSize: 5})
			ch <- response{p, e, time.Since(start).Milliseconds()}
		}()
	}
	for i, ch := range responses {
		if err := ctx.Err(); err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		var res response
		select {
		case res = <-ch:
		case <-ctx.Done():
			res.err = ctx.Err()
		}
		platform := sources[i]
		diag := diagnosticRow{Source: scrapeSourceLabel(platform), Dimension: "TEXT", ElapsedMS: res.elapsed, CandidateCount: len(res.page.Songs), Status: "OK"}
		if res.err != nil {
			diag.Status = "FAILED"
			diag.Failure = res.err.Error()
			v.SourceFailures = append(v.SourceFailures, diag.Source+"："+diag.Failure)
		} else if len(res.page.Songs) == 0 {
			diag.Status = "NO_MATCH"
		}
		v.Diagnostics.Rows = append(v.Diagnostics.Rows, diag)
		v.Diagnostics.Completed++
		if diagnosticsOnly {
			continue
		}
		for j, h := range res.page.Songs {
			if v.MetadataSource == "all" || v.MetadataSource == platform {
				t := singleReviewText{Title: h.Name, Artist: h.Artist, Album: h.Album, RecordingID: h.SongID, Source: diag.Source}
				if h.DurationMS != nil {
					t.DurationSec = float64(*h.DurationMS) / 1000
				}
				v.Text = append(v.Text, t)
				if h.CoverURL != "" {
					v.Covers = append(v.Covers, struct{ URL, Source string }{h.CoverURL, diag.Source})
				}
			}
			if j == 0 && len(m.lyrics) < 2 && (v.LyricsSource == "all" || v.LyricsSource == platform) && h.MusicInfoJSON != "" {
				b, err := resolveLX(ctx, meta.TrackURI(platform, h.MusicInfoJSON, "online", ""), "lyric", "")
				var doc struct{ Lyric, Lxlyric string }
				if err == nil && json.Unmarshal([]byte(b), &doc) == nil {
					raw := doc.Lyric
					if raw == "" {
						raw = doc.Lxlyric
					}
					if raw != "" {
						m.lyrics = append(m.lyrics, raw)
						text := []rune(raw)
						v.Lyrics = append(v.Lyrics, struct{ Source, Kind, Snippet string }{diag.Source, "LRC", string(text[:min(100, len(text))])})
					}
				}
			}
		}
	}
	if diagnosticsOnly {
		return nil
	}
	v.FailedSourceCount = len(v.SourceFailures)
	v.TextGroups = groupTextCandidates(v.Text)
	v.Stage = "review"
	v.Checked = nil
	if len(v.Text) > 0 {
		v.DefaultText = 0
		m.chooseText(0, "")
	} else {
		v.EmptyReason = "未找到匹配的歌曲，可修改关键词后重试"
	}
	if len(v.Covers) > 0 && !m.row.CoverURI.Valid {
		v.SelectedCover = 0
	}
	if len(v.Lyrics) > 0 && !m.row.Lyrics.Valid {
		v.SelectedLyrics = 0
	}
	m.available()
	if len(v.SourceFailures) == len(responses) {
		return errors.New("歌曲信息源暂时不可用")
	}
	return nil
}
func (m *desktopMatch) chooseText(i int, f string) {
	v := &m.view
	h := v.Text[i]
	if f == "" {
		v.SelectedText = i
		v.WholeTextSelected = true
	}
	if f == "" || f == "title" {
		v.ResolvedTitle = h.Title
	}
	if (f == "" || f == "artist") && h.Artist != "" {
		v.ResolvedArtist = h.Artist
	}
	if (f == "" || f == "album") && h.Album != "" {
		v.ResolvedAlbum = h.Album
	}
}
func (m *desktopMatch) available() {
	v := &m.view
	v.Available = nil
	for i, changed := range []bool{v.ResolvedTitle != v.Title && strings.TrimSpace(v.ResolvedTitle) != "", v.ResolvedArtist != v.Artist, v.ResolvedAlbum != v.Album, v.SelectedCover >= 0, v.SelectedLyrics >= 0} {
		if changed {
			v.Available = append(v.Available, scrapeFields[i].key)
		}
	}
	v.Checked = slices.Clone(v.Available)
}

type reviewSearch struct{ cancel context.CancelFunc }

func (s *scrapeService) cancelReviewSearch() {
	if s.reviewSearch != nil {
		s.reviewSearch.cancel()
		s.reviewSearch = nil
	}
}

// 调用和返回时持有服务锁。网络请求只修改自己的副本，批量进度和停止操作无需等候。
func (s *scrapeService) searchReview(ctx context.Context, m *desktopMatch, a scrapeRequest) error {
	s.cancelReviewSearch()
	request, cancel := context.WithCancel(ctx)
	defer cancel()
	job := &reviewSearch{cancel}
	s.reviewSearch = job
	next := *m
	v := &next.view
	if a.Action == "search" || a.Action == "diagnose" {
		v.TitleQuery, v.ArtistQuery, v.AlbumQuery = a.Title, a.Artist, a.Album
	}
	v.Error = ""
	v.EmptyReason = ""
	v.MatchInput = nil
	v.ResolvedTitle, v.ResolvedArtist, v.ResolvedAlbum = v.Title, v.Artist, v.Album
	v.DefaultText = -1
	v.WholeTextSelected = false
	lookup := s.lookup
	err := func() error {
		s.Unlock()
		defer s.Lock()
		return next.querySources(request, lookup, a.Action == "diagnose")
	}()
	if s.reviewSearch != job {
		return changedScrape
	}
	s.reviewSearch = nil
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if a.Action == "diagnose" {
		// 诊断与重新搜索共用查询，但不替换审核中的手动编辑、勾选和歌词原文。
		if err != nil {
			v.Diagnostics.Error = err.Error()
		}
		m.view.TitleQuery, m.view.ArtistQuery, m.view.AlbumQuery = a.Title, a.Artist, a.Album
		m.view.Diagnostics = v.Diagnostics
		return nil
	}
	if err != nil {
		v.Error = err.Error()
	}
	s.review = &next
	return nil
}

func (s *scrapeService) single(ctx context.Context, a scrapeRequest, out any) error {
	if a.Action == "open" {
		row, err := scrapeSong(ctx, a.ID)
		if err != nil {
			return err
		}
		s.review = newDesktopMatch(row)
		if i := slices.Index(a.Queue, a.ID); i >= 0 && i+1 < len(a.Queue) {
			s.review.view.NextID = a.Queue[i+1]
		}
	}
	m := s.review
	if m == nil || m.row.ID != a.ID || a.Revision != 0 && a.Revision != m.view.Revision && a.Action != "open" {
		return changedScrape
	}
	switch a.Action {
	case "open", "search", "retrySources", "diagnose":
		if err := s.searchReview(ctx, m, a); err != nil {
			return err
		}
		m = s.review
	case "", "lyricsPreview":
	default:
		s.cancelReviewSearch()
	}
	v := &m.view
	switch a.Action {
	case "leave":
		s.review = nil
		return nil
	case "", "stopDiagnostics", "clearSavedDraft", "open", "search", "retrySources", "diagnose":
	case "saveKeywords":
		v.TitleQuery, v.ArtistQuery, v.AlbumQuery = a.Title, a.Artist, a.Album
	case "metadataSource", "lyricsSource":
		if !slices.Contains(reviewPlatforms, a.Value) {
			return changedScrape
		}
		if a.Action == "metadataSource" {
			v.MetadataSource = a.Value
			v.MetadataLabel = metadataSourceLabel(a.Value)
		} else {
			v.LyricsSource = a.Value
			v.LyricsLabel = scrapeSourceLabel(a.Value)
		}
		v.SourcesChanged = true
	case "editFields":
		v.ResolvedTitle, v.ResolvedArtist, v.ResolvedAlbum = a.Title, a.Artist, a.Album
		m.available()
	case "text", "textField":
		if a.Index < 0 || a.Index >= len(v.Text) {
			return changedScrape
		}
		m.chooseText(a.Index, a.Field)
		m.available()
	case "cover":
		if a.Index < 0 || a.Index >= len(v.Covers) {
			return changedScrape
		}
		v.SelectedCover = a.Index
		m.available()
	case "lyrics", "lyricsPreview":
		if a.Index < 0 || a.Index >= len(m.lyrics) {
			return changedScrape
		}
		if a.Action == "lyricsPreview" {
			return desktopReply(out, map[string]string{"text": m.lyrics[a.Index]})
		}
		v.SelectedLyrics = a.Index
		m.available()
	case "toggle":
		if !slices.Contains(v.Available, a.Field) {
			return changedScrape
		}
		v.Checked = setField(v.Checked, a.Field, !slices.Contains(v.Checked, a.Field))
	case "setChecked":
		v.Checked = nil
		if a.Checked {
			v.Checked = slices.Clone(v.Available)
		}
	case "matchAi":
		input := &matchInput{Seq: int(v.Revision % 1000000000), Search: matchFields{v.TitleQuery, v.ArtistQuery, v.AlbumQuery}}
		input.Original.matchFields = matchFields{v.Title, v.Artist, v.Album}
		input.Original.Duration = float64(m.row.DurationMs) / 1000
		for i, t := range v.Text {
			input.Text = append(input.Text, matchText{matchFields: matchFields{t.Title, t.Artist, t.Album}, Source: t.Source, Duration: t.DurationSec, ID: fmt.Sprintf("t%d", i)})
		}
		for i, l := range v.Lyrics {
			input.Lyrics = append(input.Lyrics, matchLyric{ID: fmt.Sprintf("l%d", i), Source: l.Source, Format: l.Kind, Excerpt: l.Snippet})
		}
		v.MatchInput = input
		v.AI = singleReviewAI{Running: true}
	case "cancelAi":
		v.MatchInput = nil
		v.AI = singleReviewAI{}
	case "finishAi":
		if v.MatchInput == nil || a.Seq != v.MatchInput.Seq {
			return changedScrape
		}
		v.MatchInput = nil
		v.AI = a.singleReviewAI
		v.AI.Ready = v.AI.Error == ""
	case "apply":
		if s.stop != nil || v.Stage != "review" || len(v.Checked) == 0 {
			return changedScrape
		}
		if err := writeDesktopSong(ctx, time.Now().UTC().Format("20060102T150405.000000000"), m, v.Checked); err != nil {
			return err
		}
		v.Stage = "success"
		v.WrittenID = m.row.ID
	default:
		return errors.New("当前刮削来源不支持此操作")
	}
	if a.Action != "" {
		v.Revision++
	}
	// 只在启动匹配时交付输入，轮询不应触发客户端取消并重启在途的匹配。
	reply := *v
	if a.Action != "matchAi" {
		reply.MatchInput = nil
	}
	return desktopReply(out, &reply)
}
