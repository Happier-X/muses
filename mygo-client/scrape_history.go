package main

import (
	"context"
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type scrapeHistory struct {
	Restoring bool
	Version   int
	Message   string
	Batches   []struct {
		ID, Date string
		Songs    []struct{ ID, Title, Artist string }
	}
}

type scrapeHistoryEntry struct {
	journal, id, title, artist, date string
}

type scrapeHistoryPreview struct {
	Token                                  int64
	Title, Date, Blocker, CoverDescription string
	FileSnapshotKnown, HasHistoricalCover  bool
	HasCurrentCover                        bool
	Changes                                []struct{ Label, Current, Historical string }
}

func (v *screen) scrapeHistoryScreen(router *ui.Router) {
	ui.DynamicOn(func() bool { return router.Path() == "/scrape-history" }, func(visible bool) {
		if !visible {
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		view := ui.Current()
		busy := ui.NewSignal(false)
		status := ui.NewSignal("")
		selected := ui.NewSignal[*scrapeHistoryEntry](nil)
		history := ui.NewAsync(func() string { return scrapePath }, func(ctx context.Context, path string) (scrapeHistory, error) {
			request, stop := context.WithTimeout(ctx, 8*time.Second)
			defer stop()
			var data scrapeHistory
			err := call(request, path, map[string]string{"action": "history"}, &data)
			return data, err
		})
		refresh := func() {
			if !busy.Get() {
				ui.Refresh(history)
			}
		}
		isBusy := func() bool { return busy.Get() || history.Peek().Restoring }
		var cancelPoll func()
		var poll func()
		poll = func() {
			if history.Peek().Restoring {
				refresh()
			}
			cancelPoll = view.After(2*time.Second, poll)
		}
		cancelPoll = view.After(2*time.Second, poll)
		ui.OnCleanup(func() { cancelPoll() })
		restore := func(token int64) {
			if isBusy() {
				return
			}
			selected.Set(nil)
			status.Set("")
			busy.Set(true)
			go func() {
				request, stop := context.WithTimeout(ctx, 15*time.Second)
				defer stop()
				var data scrapeHistory
				err := call(request, scrapePath, map[string]any{"action": "restoreHistory", "token": token}, &data)
				view.Post(func() {
					if ctx.Err() != nil {
						return
					}
					busy.Set(false)
					if err != nil {
						status.Set(err.Error())
					}
					refresh()
				})
			}()
		}
		ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Align(s.Center), s.Gap(12), s.Padding(0, 16)).Children(func() {
			ui.Button("返回").Style(flatControl()).Disabled(busy.Get).OnClick(router.Back)
			ui.Text("标签历史").Style(s.Grow(1), s.FontSize(18), s.FontWeight(s.Semibold))
			ui.Button("刷新").Style(flatControl()).Disabled(busy.Get).OnClick(refresh)
		})
		ui.Dynamic(func() { chartMessage(status.Get()) })
		ui.Errored(func(err error, retry func()) {
			chartMessage(err.Error())
			ui.Button("重试").Style(flatControl()).OnClick(retry)
		}, func() {
			ui.Loading(func() { chartMessage("正在加载…") }, func() {
				ui.Watch(func() int { return history.Get().Version }, func(version, _ int) {
					if version > 0 {
						select {
						case v.reload <- struct{}{}:
						default:
						}
					}
				})
				ui.Dynamic(func() {
					data := history.Get()
					chartMessage(data.Message)
					if data.Restoring {
						chartMessage("正在恢复歌曲标签…")
					}
					scrapeHistoryRows(data, isBusy, func(entry scrapeHistoryEntry) { selected.Set(&entry) })
				})
			})
		})
		ui.DialogFor(selected, func(entry *scrapeHistoryEntry, panel ui.Element) {
			panel.Label("预览恢复").Children(func() {
				ui.Text(entry.title).Style(s.FontSize(18), s.FontWeight(s.Semibold), s.SingleLine(true))
				loadExplorePart(*entry, func(ctx context.Context, entry scrapeHistoryEntry) (scrapeHistoryPreview, error) {
					var preview scrapeHistoryPreview
					err := call(ctx, scrapePath, map[string]string{"action": "historyPreview", "journalId": entry.journal, "id": entry.id}, &preview)
					return preview, err
				}, func(data scrapeHistoryPreview) {
					scrapeHistoryDetails(entry.id, data)
					ui.Button("确认恢复").Disabled(func() bool { return isBusy() || data.Blocker != "" }).
						OnClick(func() { restore(data.Token) })
				})
				ui.Button("关闭").Style(flatControl()).OnClick(func() { selected.Set(nil) })
			})
		})
	})
}

func scrapeHistoryRows(data scrapeHistory, busy func() bool, open func(scrapeHistoryEntry)) {
	var rows []scrapeHistoryEntry
	for _, batch := range data.Batches {
		rows = append(rows, scrapeHistoryEntry{journal: batch.ID, date: batch.Date})
		for _, track := range batch.Songs {
			rows = append(rows, scrapeHistoryEntry{journal: batch.ID, id: track.ID, title: track.Title, artist: track.Artist})
		}
	}
	if len(rows) == 0 {
		chartMessage("暂无标签历史")
		return
	}
	chartMessage(fmt.Sprintf("最近 %d 个写回批次", len(data.Batches)))
	ui.List(rows, func(row scrapeHistoryEntry) string { return row.journal + "/" + row.id }, func(row scrapeHistoryEntry, _ ui.ListRow) {
		if row.id == "" {
			ui.Text(scrapeHistoryDate(row.date)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Padding(8, 12))
			return
		}
		label := row.title
		if row.artist != "" {
			label += " · " + row.artist
		}
		ui.Button(label).Style(flatControl(), s.Width(s.Fill), s.Height(42), s.SingleLine(true)).
			Disabled(busy).OnClick(func() { open(row) })
	}).RowHeight(44).Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Padding(0, 12))
}

func scrapeHistoryDate(value string) string {
	if date, err := time.Parse(time.RFC3339, value); err == nil {
		return date.Local().Format(time.DateTime)
	}
	return value
}

func scrapeHistoryDetails(id string, data scrapeHistoryPreview) {
	ui.Column().Style(s.Width(s.Fill), s.Height(300), s.Overflow(s.ScrollY), s.Gap(8)).Children(func() {
		snapshot := "曲库快照"
		if data.FileSnapshotKnown {
			snapshot = "文件标签快照"
		}
		ui.Text(scrapeHistoryDate(data.Date)+" · "+snapshot).Style(s.Width(s.Fill), s.FontSize(13))
		for _, change := range data.Changes {
			title := change.Label
			if change.Label == "歌词" {
				title += "（前 300 字）"
			}
			ui.Column().Style(s.Width(s.Fill), s.Padding(8), s.Gap(4), s.Radius(8), s.Background(s.Palette.Surface)).Children(func() {
				ui.Text(title).Style(s.FontWeight(s.Semibold))
				ui.Text("当前  "+historyDisplayValue(change.Current)).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
				ui.Text("恢复为  " + historyDisplayValue(change.Historical)).Style(s.Width(s.Fill))
			})
		}
		if data.CoverDescription != "" {
			ui.Text("封面：" + data.CoverDescription).Style(s.Width(s.Fill))
		}
		if data.HasHistoricalCover {
			scrapeHistoryCovers(id, data)
		}
		if data.Blocker != "" {
			ui.Text(data.Blocker).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
		} else {
			ui.Text("恢复会写入音频文件，并把恢复前的标签保存为新版本。").Style(s.Width(s.Fill), s.FontSize(13))
		}
	})
}

func historyDisplayValue(value string) string {
	if value == "" {
		return "空"
	}
	return value
}

func scrapeHistoryCovers(id string, data scrapeHistoryPreview) {
	square := s.Of(s.Width(s.Fill), s.AspectRatio(1))
	ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(4)).Children(func() {
			ui.Text("当前曲库封面").Style(s.FontSize(13))
			currentID := ""
			if data.HasCurrentCover {
				currentID = id
			}
			collectionArtwork(currentID, "暂无封面", 8, square)
		})
		ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(4)).Children(func() {
			ui.Text("历史主封面").Style(s.FontSize(13))
			loadExplorePart(data.Token, func(ctx context.Context, token int64) (*ui.Bitmap, error) {
				var reply struct{ Image []byte }
				err := call(ctx, scrapePath, map[string]any{"action": "historyCover", "token": token}, &reply)
				if err != nil {
					return nil, err
				}
				return decodeScrapeCover(reply.Image)
			}, func(bitmap *ui.Bitmap) {
				artworkTile(func() *ui.Bitmap { return bitmap }, "历史封面", 8, ui.Contain, square)
			})
		})
	})
}
