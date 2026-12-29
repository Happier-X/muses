package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestSearchProviderOrderAndBound(t *testing.T) {
	providers := []searchPlatform{{ID: "kw"}, {ID: "tx"}, {ID: "wy"}, {ID: "kg"}, {ID: "mg"}}
	started := make(chan string, len(providers))
	release := make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	var active atomic.Int32
	lookup := func(ctx context.Context, req providerRequest) (providerPage, error) {
		if req.Keyword != "测试" || req.Page != 1 || req.PageSize != 30 || req.AppendTo != "" {
			t.Error(req)
		}
		if active.Add(1) > 3 {
			t.Error("并发超过限制")
		}
		defer active.Add(-1)
		started <- req.Platform
		select {
		case <-release:
		case <-ctx.Done():
			return providerPage{}, ctx.Err()
		}
		if req.Platform == "tx" {
			return providerPage{}, errors.New("平台不可用")
		}
		return providerPage{PageID: req.Platform, Songs: []catalogSong{{Platform: req.Platform, SongID: "1", Name: "歌"}}}, nil
	}
	type response struct {
		groups []searchPlatform
		err    error
	}
	done := make(chan response, 1)
	go func() { g, err := searchProviders(ctx, " 测试 ", providers, lookup, nil); done <- response{g, err} }()
	var first []string
	for range 3 {
		select {
		case name := <-started:
			first = append(first, name)
		case <-ctx.Done():
			t.Fatal("没有并行加载")
		}
	}
	close(release)
	slices.Sort(first)
	if !slices.Equal(first, []string{"kw", "tx", "wy"}) {
		t.Fatal(first)
	}
	result := <-done
	if result.err != nil || len(result.groups) != 5 {
		t.Fatal(result)
	}
	for i, g := range result.groups {
		if g.ID != providers[i].ID || providers[i].LoadedPage != 0 {
			t.Fatal(g)
		}
		if g.ID == "tx" {
			if g.Error != "平台不可用" || g.LoadedPage != 0 {
				t.Fatal(g)
			}
		} else if g.LoadedPage != 1 || len(g.Results.Songs) != 1 || g.Results.Songs[0].ID != "online:"+g.ID+":1" {
			t.Fatal(g)
		}
	}
}

func TestSearchAppendAndStalePage(t *testing.T) {
	first := make([]catalogSong, onlinePageSize)
	for i := range first {
		first[i] = catalogSong{Platform: "kw", SongID: fmt.Sprint(i), Name: "首版"}
	}
	calls := 0
	lookup := func(_ context.Context, req providerRequest) (providerPage, error) {
		calls++
		if req.Platform != "kw" {
			t.Fatal("误查其他平台")
		}
		if req.Page == 1 {
			return providerPage{PageID: "p1", Songs: first}, nil
		}
		if req.Page != 2 || req.AppendTo != "p1" {
			t.Fatal(req)
		}
		more := false
		return providerPage{"p2", []catalogSong{{Platform: "kw", SongID: "0", Name: "重复"}, {Platform: "kw", SongID: "30", Name: "新歌"}}, &more}, nil
	}
	groups, err := searchProviders(t.Context(), "测试", []searchPlatform{{ID: "kw"}}, lookup, nil)
	if err != nil || len(groups) != 1 || !groups[0].Results.HasMore {
		t.Fatal(groups, err)
	}
	if _, err := searchNextPage(t.Context(), lookup, "别的歌", groups[0]); err == nil {
		t.Fatal("旧页被复用")
	}
	page, err := searchNextPage(t.Context(), lookup, "测试", groups[0])
	if err != nil || page.HasMore || len(page.Songs) != 31 || page.Songs[0].Title != "首版" || page.Songs[30].Title != "新歌" || len(groups[0].Results.Songs) != 30 {
		t.Fatal(page, err)
	}
	groups[0].Results = page
	if _, err := searchNextPage(t.Context(), lookup, "测试", groups[0]); err == nil || calls != 2 {
		t.Fatal("末页继续请求")
	}
}

func TestSearchCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	lookup := func(ctx context.Context, req providerRequest) (providerPage, error) {
		cancel()
		return providerPage{PageID: "expired"}, nil
	}
	groups, err := searchProviders(ctx, "搜索", []searchPlatform{{ID: "a"}, {ID: "b"}}, lookup, nil)
	if !errors.Is(err, context.Canceled) || groups != nil {
		t.Fatal(groups, err)
	}
}
func TestSearchCatalogLabels(t *testing.T) {
	for _, test := range []struct{ platform, info, quality, performance string }{
		{"wy", `{"originCoverType":1,"catalogQuality":"SQ"}`, "SQ", "原唱"},
		{"wy", `{"originCoverType":"1","catalogQuality":"Hi-Res"}`, "Hi-Res", "原唱"},
		{"wy", `{"originCoverType":2,"catalogQuality":"HQ"}`, "HQ", ""},
		{"kg", `{"originCoverType":1,"catalogQuality":"标准"}`, "标准", ""},
		{"tx", `{"catalogPerformance":"original","catalogQuality":"未知"}`, "", "原唱"},
		{"kw", `{"catalogPerformance":"original"}`, "", "原唱"},
		{"mg", `{"catalogPerformance":"original"}`, "", "原唱"},
		{"wy", "无效", "", ""},
	} {
		track := catalogSong{Platform: test.platform, SongID: "7", Name: "原唱版", MusicInfoJSON: test.info, CoverURL: "  "}.displaySong()
		if track.PerformanceLabel != test.performance || track.QualityLabel != test.quality || track.HasCover || track.DurationMs != 0 {
			t.Fatal(test, track)
		}
	}
}

func TestSearchPreservesCompletedGroupsOnTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	lookup := func(ctx context.Context, r providerRequest) (providerPage, error) {
		if r.Platform == "slow" {
			<-ctx.Done()
			return providerPage{}, ctx.Err()
		}
		return providerPage{PageID: "completed"}, nil
	}
	groups, err := searchProviders(ctx, "测试", []searchPlatform{{ID: "slow"}, {ID: "fast"}}, lookup, nil)
	if err != nil || len(groups) != 2 || groups[0].Error == "" || groups[1].Results.PageID != "completed" {
		t.Fatal(groups, err)
	}
}
