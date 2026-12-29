package main

import (
	"context"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type searchPageStatus struct {
	loading bool
	failure string
}

// 分页状态归搜索页所有，滚出可视范围或切换音源筛选时保留进度。
type searchPaging struct {
	groups *ui.Signal[[]searchPlatform]
	lookup providerLookup
	post   func(func())
	ctx    context.Context
	cancel context.CancelFunc
	status map[string]*ui.Signal[searchPageStatus]
}

func newSearchPaging(groups *ui.Signal[[]searchPlatform], lookup providerLookup) *searchPaging {
	p := &searchPaging{
		groups: groups, lookup: lookup, post: ui.Current().Post,
		status: make(map[string]*ui.Signal[searchPageStatus]),
	}
	for _, platform := range catalogPlatforms() {
		p.status[platform.ID] = ui.NewSignal(searchPageStatus{})
	}
	p.ctx, p.cancel = context.WithCancel(context.Background())
	ui.OnCleanup(func() { p.cancel() })
	return p
}

func (p *searchPaging) reset() {
	p.cancel()
	p.ctx, p.cancel = context.WithCancel(context.Background())
	for _, status := range p.status {
		status.Set(searchPageStatus{})
	}
}

func (p *searchPaging) load(group searchPlatform) {
	status := p.status[group.ID]
	if status == nil || status.Peek().loading || !group.Results.HasMore || p.ctx.Err() != nil {
		return
	}
	samePage := func(item searchPlatform) bool {
		return item.ID == group.ID && item.term == group.term && item.Results.PageID == group.Results.PageID
	}
	if !slices.ContainsFunc(p.groups.Peek(), samePage) {
		return
	}
	status.Set(searchPageStatus{loading: true})
	parent := p.ctx
	go func() {
		request, cancel := context.WithTimeout(parent, 25*time.Second)
		defer cancel()
		data, err := searchNextPage(request, p.lookup, group.term, group)
		p.post(func() {
			if parent.Err() != nil {
				return
			}
			current := p.groups.Peek()
			index := slices.IndexFunc(current, samePage)
			if index < 0 {
				status.Set(searchPageStatus{})
				return
			}
			status.Set(searchPageStatus{failure: message(err)})
			if err == nil {
				next := slices.Clone(current)
				next[index].Results = data
				next[index].LoadedPage++
				p.groups.Set(next)
			}
		})
	}()
}

func (p *searchPaging) footer(group searchPlatform) {
	status := p.status[group.ID]
	ui.Column().Style(s.Width(s.Fill), s.MinHeight(36), s.Align(s.Center), s.Justify(s.Center), s.Padding(4, 12)).Children(func() {
		ui.DynamicOn(status.Get, func(state searchPageStatus) {
			if state.loading {
				ui.Spinner().Label("正在加载更多歌曲").Style(s.Size(18))
				return
			}
			label := "加载更多"
			if state.failure != "" {
				chartMessage(state.failure)
				label = "重试加载更多"
			}
			ui.Button(label).Style(flatControl(), s.FontSize(13), s.TextColor(s.Palette.Accent)).OnClick(func() { p.load(group) })
		})
	})
}
