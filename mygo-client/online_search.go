package main

import (
	"context"
	"encoding/json"
	"errors"

	"strings"
	"sync"
)

const onlinePageSize = 30

// 目录元数据只用于展示。播放引用中的实际音质由宿主按用户偏好选择。
func (c catalogSong) displaySong() song {
	track := song{ID: "online:" + c.Platform + ":" + c.SongID, Title: c.Name, Artist: c.Artist, Album: c.Album, HasCover: strings.TrimSpace(c.CoverURL) != ""}
	if c.DurationMS != nil {
		track.DurationMs = *c.DurationMS
	}
	var info catalogObject
	dec := json.NewDecoder(strings.NewReader(c.MusicInfoJSON))
	dec.UseNumber()
	if json.Valid([]byte(c.MusicInfoJSON)) && dec.Decode(&info) == nil {
		switch q := info.str("catalogQuality"); q {
		case "Hi-Res", "SQ", "HQ", "标准":
			track.QualityLabel = q
		}
		if c.Platform == "wy" && info.number("originCoverType") == 1 || info.str("catalogPerformance") == "original" {
			track.PerformanceLabel = "原唱"
		}
	}
	return track
}

// 与宿主登记的队列一致，跨页重复歌曲保留第一次出现时的顺序和版本。
func appendCatalog(previous []song, rows []catalogSong) []song {
	out := make([]song, len(previous), len(previous)+len(rows))
	copy(out, previous)
	seen := make(map[string]bool, cap(out))
	for _, item := range previous {
		seen[item.ID] = true
	}
	for _, row := range rows {
		id := "online:" + row.Platform + ":" + row.SongID
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, row.displaySong())
	}
	return out
}

type providerPage struct {
	PageID  string
	Songs   []catalogSong
	HasMore *bool
}
type providerRequest struct {
	Keyword  string `json:"keyword"`
	Platform string `json:"platform"`
	Page     int    `json:"page"`
	PageSize int    `json:"pageSize"`
	AppendTo string `json:"appendTo,omitempty"`
}

type providerLookup func(context.Context, providerRequest) (providerPage, error)

func fetchProviderPage(ctx context.Context, request providerRequest) (providerPage, error) {
	page, err := queryCatalog(ctx, request)
	if err != nil {
		return providerPage{}, err
	}
	return publishSearchPage(ctx, request, page)
}

func publishSearchPage(ctx context.Context, request providerRequest, page providerPage) (providerPage, error) {
	var registration struct{ PageID string }
	err := call(ctx, "/explore/publish", map[string]any{"platform": request.Platform, "appendTo": request.AppendTo, "songs": page.Songs}, &registration)
	page.PageID = registration.PageID
	return page, err
}

func catalogPlatforms() []searchPlatform {
	return []searchPlatform{{ID: "kw", Name: "酷我音乐"}, {ID: "tx", Name: "QQ音乐"}, {ID: "wy", Name: "网易云音乐"}, {ID: "kg", Name: "酷狗音乐"}, {ID: "mg", Name: "咪咕音乐"}}
}

func searchNextPage(ctx context.Context, lookup providerLookup, keyword string, current searchPlatform) (searchPage, error) {
	term := strings.TrimSpace(keyword)
	if term == "" {
		return searchPage{}, errors.New("请输入歌曲或歌手")
	}
	if err := ctx.Err(); err != nil {
		return searchPage{}, err
	}
	if current.ID == "" || current.LoadedPage < 0 ||
		current.LoadedPage == 0 && current.Results.PageID != "" ||
		current.LoadedPage > 0 && (current.term != term || !current.Results.HasMore || current.Results.PageID == "") {
		return searchPage{}, errors.New("搜索结果已失效，请重新搜索")
	}
	raw, err := lookup(ctx, providerRequest{term, current.ID, current.LoadedPage + 1, onlinePageSize, current.Results.PageID})
	if err != nil {
		return searchPage{}, err
	}
	if err := ctx.Err(); err != nil {
		return searchPage{}, err
	}
	if raw.PageID == "" || raw.PageID == current.Results.PageID {
		return searchPage{}, errors.New("搜索页登记失败，请重新搜索")
	}
	for _, r := range raw.Songs {
		if r.Platform != current.ID || r.SongID == "" {
			return searchPage{}, errors.New("搜索平台返回了无效曲目")
		}
	}
	more := len(raw.Songs) >= onlinePageSize
	if raw.HasMore != nil {
		more = *raw.HasMore
	}
	return searchPage{PageID: raw.PageID, HasMore: more, Songs: appendCatalog(current.Results.Songs, raw.Songs)}, nil
}

// 每个工作协程只写自己的结果槽位。慢平台或失败的平台都不会改变列表顺序。
func searchProviders(ctx context.Context, keyword string, providers []searchPlatform, lookup providerLookup) ([]searchPlatform, error) {
	term := strings.TrimSpace(keyword)
	if term == "" {
		return nil, errors.New("请输入歌曲或歌手")
	}
	if len(providers) == 0 {
		return nil, errors.New("暂无可用的搜索平台")
	}
	groups := make([]searchPlatform, len(providers))
	jobs := make(chan int, len(providers))
	for i := range providers {
		jobs <- i
	}
	close(jobs)
	var wg sync.WaitGroup
	for range min(3, len(providers)) {
		wg.Go(func() {
			for i := range jobs {
				if ctx.Err() != nil {
					return
				}
				p := providers[i]
				group := searchPlatform{ID: p.ID, Name: p.Name, term: term}
				page, err := searchNextPage(ctx, lookup, term, group)
				if err != nil {
					group.Error = message(err)
				} else {
					group.LoadedPage = 1
					group.Results = page
				}
				groups[i] = group
			}
		})
	}
	wg.Wait()
	// 切换关键词时丢弃整组结果，截止时间到达时保留已成功的部分。
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		for i, p := range providers {
			if groups[i].LoadedPage == 0 && (groups[i].ID == "" || groups[i].Error == context.DeadlineExceeded.Error()) {
				groups[i] = searchPlatform{ID: p.ID, Name: p.Name, term: term, Error: "搜索超时，请稍后重试"}
			}
		}
		return groups, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return groups, nil
}
