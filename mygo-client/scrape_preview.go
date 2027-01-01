package main

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 版本号只用于提交操作，不能放进行数据，否则勾选一首也会重建全部可见行。
type previewKey struct{ section, id string }
type previewRow struct {
	key       previewKey
	candidate scrapeCandidate
	title     string
}
type previewModel struct {
	rows                       []previewRow
	selected                   map[string][]string
	fields, available, pending int
	summary                    string
}

func makePreview(data *scrapeSnapshot) *previewModel {
	p := &previewModel{}
	if data == nil || data.Stage != "preview" {
		return p
	}
	count := len(data.Candidates) + len(data.Unmatched) + len(data.NetworkFailed)
	pending := make(map[string]struct{}, count)
	p.rows = make([]previewRow, 0, count+2)
	selected := 0
	for i := range data.Candidates {
		if len(data.Candidates[i].CheckedFields) > 0 {
			selected++
		}
	}
	p.selected = make(map[string][]string, selected)
	for i := range data.Candidates {
		item := &data.Candidates[i]
		pending[item.ID] = struct{}{}
		p.available += len(item.Fields)
		if len(item.CheckedFields) > 0 {
			p.selected[item.ID] = item.CheckedFields
			p.fields += len(item.CheckedFields)
		}
		p.rows = append(p.rows, previewRow{key: previewKey{"candidate", item.ID}, candidate: *item})
	}
	add := func(section, title string, items []scrapeMissingSong) {
		if len(items) == 0 {
			return
		}
		p.rows = append(p.rows, previewRow{key: previewKey{section + "Header", ""}, title: fmt.Sprintf("%s · %d 首", title, len(items))})
		for _, item := range items {
			pending[item.ID] = struct{}{}
			p.rows = append(p.rows, previewRow{key: previewKey{section, item.ID}, title: item.Title})
		}
	}
	add("missing", "未找到匹配", data.Unmatched)
	add("failed", "请求失败", data.NetworkFailed)
	p.pending = len(pending)
	p.summary = fmt.Sprintf("候选 %d · 未匹配 %d · 失败 %d", len(data.Candidates), len(data.Unmatched), len(data.NetworkFailed))
	return p
}

func scrapePreviewContent(state *ui.Signal[*scrapeSnapshot], scroll *ui.ScrollState, expanded *ui.Signal[string], busy func() bool, act func(string, string), send func(map[string]any), choose func(), openReview func(string)) {
	model := ui.NewMemo(func() *previewModel { return makePreview(state.Get()) })
	revision := func() int64 { return state.Peek().Revision }
	ui.DynamicOn(func() string { return model.Get().summary }, func(summary string) { scrapeSummary("匹配结果", summary) })
	ui.DynamicOn(func() int { return model.Get().pending }, func(count int) {
		if count == 0 {
			scrapeSummary("暂无可核对结果", "返回队列可继续匹配尚未处理的歌曲。")
			return
		}
		scrapeActions(func() {
			ui.Button("批量选择").Style(flatControl()).Disabled(func() bool { return busy() || model.Get().available == 0 }).OnClick(choose)
			ui.Button(fmt.Sprintf("逐首核对（%d）", count)).Style(flatControl()).Disabled(busy).OnClick(func() { send(map[string]any{"action": "startReviewQueue", "revision": revision()}) })
		})
	})
	list := ui.List(func() []previewRow { return model.Get().rows }, func(row previewRow) previewKey { return row.key }, func(row previewRow, _ ui.ListRow) {
		ui.Column().Style(s.Width(s.Fill), s.Padding(5, 0), s.Gap(10)).Children(func() {
			switch row.key.section {
			case "candidate":
				scrapeCandidateRow(row.candidate, revision, expanded, busy, send, openReview)
			case "missingHeader":
				scrapeSummary(row.title, "修改搜索词或重新匹配")
			case "failedHeader":
				scrapeSummary(row.title, "网络异常或服务繁忙，请稍后重试。")
				ui.Button("重试这些歌曲").Style(flatControl()).Disabled(busy).OnClick(func() { act("retryThrottled", "") })
			default:
				scrapeActions(func() {
					ui.Text(row.title).Style(s.Width(0), s.Grow(1), s.SingleLine(true))
					ui.Button("修改搜索词").Style(flatControl()).Disabled(busy).OnClick(func() { openReview(row.key.id) })
					ui.Button("重新匹配").Style(flatControl()).Disabled(busy).OnClick(func() { act("retry", row.key.id) })
				})
			}
		})
	}).EstimatedRowHeight(84).Style(s.Width(s.Fill), s.Height(0), s.Grow(1))
	list.TrackScroll(scroll)
	ui.DynamicOn(func() string {
		p := model.Get()
		if len(p.selected) == 0 {
			return "尚未选择变更"
		}
		return fmt.Sprintf("已选 %d 首 · %d 项变更", len(p.selected), p.fields)
	}, chartMessage)
	scrapeActions(func() {
		ui.Button("返回队列").Style(flatControl(), s.Width(0), s.Grow(1)).Disabled(busy).OnClick(func() { act("queue", "") })
		ui.Button(func() string {
			if n := len(model.Get().selected); n > 0 {
				return fmt.Sprintf("应用到 %d 首", n)
			}
			return "应用变更"
		}).Style(s.Width(0), s.Grow(2)).Disabled(func() bool { return busy() || len(model.Get().selected) == 0 }).OnClick(func() {
			send(map[string]any{"action": "apply", "revision": revision(), "fields": model.Peek().selected})
		})
	})
}
