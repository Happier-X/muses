package main

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"strconv"
	"strings"
	"sync"
)

const onlinePageSize = 30

// 目录元数据只用于展示。播放引用中的实际音质由宿主按用户偏好选择。
func (c catalogSong) displaySong() song {
	return c.displayWithID("online:" + c.Platform + ":" + c.SongID)
}

// 展示只读取三个标签。保留原始值以兼容数字、字符串和类型不符的单个字段。
func catalogLabel(raw jsontext.Value) string {
	if raw.Kind() == '"' {
		var label string
		if json.Unmarshal(raw, &label) == nil {
			return label
		}
	} else if raw.Kind() == '0' {
		return string(raw)
	}
	return ""
}

func (c catalogSong) displayWithID(id string) song {
	track := song{ID: id, Title: c.Name, Artist: c.Artist, Album: c.Album, HasCover: strings.TrimSpace(c.CoverURL) != ""}
	if c.DurationMS != nil {
		track.DurationMs = *c.DurationMS
	}
	var info struct {
		Quality     jsontext.Value `json:"catalogQuality"`
		Performance jsontext.Value `json:"catalogPerformance"`
		Origin      jsontext.Value `json:"originCoverType"`
	}
	if c.MusicInfoJSON != "" && jsonv2.Unmarshal([]byte(c.MusicInfoJSON), &info, jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true)) == nil {
		switch q := catalogLabel(info.Quality); q {
		case "Hi-Res", "SQ", "HQ", "标准":
			track.QualityLabel = q
		}
		var origin int64
		if c.Platform == "wy" && len(info.Origin) > 0 {
			origin, _ = strconv.ParseInt(catalogLabel(info.Origin), 10, 64)
		}
		if origin == 1 || catalogLabel(info.Performance) == "original" {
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
		out = append(out, row.displayWithID(id))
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
	var err error
	page.PageID, err = registerCatalog(ctx, request.Platform, request.AppendTo, page.Songs)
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

// 每个工作协程只写自己的结果槽位。进度回调可能并发执行，只交付已完成的平台。
func searchProviders(ctx context.Context, keyword string, providers []searchPlatform, lookup providerLookup,
	progress func(int, searchPlatform)) ([]searchPlatform, error) {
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
				if progress != nil && ctx.Err() == nil {
					progress(i, group)
				}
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
