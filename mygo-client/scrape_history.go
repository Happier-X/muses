package main

import (
	"context"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type scrapeHistory struct {
	Restoring bool
	Version   int
	Message   string
	Batches   []historyBatch
}

type scrapeHistoryEntry struct{ journal, id string }

type scrapeHistoryPreview struct {
	Token                                             int64
	Date, Blocker, CoverDescription, HistoricalLyrics string
	FileSnapshotKnown, HasHistoricalCover             bool
	Changes                                           []historyChange
}

func scrapeHistorySheet(open *ui.Signal[*struct{}], syncBatch func()) {
	busy := ui.NewSignal(false)
	toolActionSheet(open, "标签历史", func(_ *struct{}, close func()) {
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		view := ui.Current()
		entry := ui.NewSignal(scrapeHistoryEntry{})
		status := ui.NewSignal("")
		history := ui.NewSignal[*scrapeHistory](nil)
		fetching := ui.NewSignal(false)
		refresh := func() {
			if fetching.Peek() || ctx.Err() != nil {
				return
			}
			fetching.Set(true)
			go func() {
				request, stop := context.WithTimeout(ctx, 8*time.Second)
				defer stop()
				var data scrapeHistory
				err := call(request, scrapePath, map[string]any{"action": "history"}, &data)
				if err == nil && data.Batches == nil {
					data.Batches, err = readScrapeBatches(request)
				}
				view.Post(func() {
					if ctx.Err() != nil {
						return
					}
					fetching.Set(false)
					if err != nil {
						status.Set(err.Error())
						return
					}
					previous := history.Peek()
					history.Set(&data)
					if busy.Peek() && previous != nil && data.Version != previous.Version {
						entry.Set(scrapeHistoryEntry{})
						busy.Set(false)
						syncBatch()
					}
				})
			}()
		}
		view.Post(refresh)
		restore := func(token int64) {
			if busy.Peek() {
				return
			}
			busy.Set(true)
			status.Set("")
			go func() {
				request, stop := context.WithTimeout(ctx, 15*time.Second)
				defer stop()
				var data scrapeHistory
				err := call(request, scrapePath, map[string]any{"action": "restoreHistory", "token": token}, &data)
				view.Post(func() {
					if ctx.Err() != nil {
						return
					}
					if err != nil {
						busy.Set(false)
						status.Set(err.Error())
						return
					}
					refresh()
				})
			}()
		}
		var stopPoll func()
		var poll func()
		poll = func() {
			if data := history.Peek(); data != nil && data.Restoring && status.Peek() == "" {
				refresh()
			}
			stopPoll = view.After(time.Second, poll)
		}
		stopPoll = view.After(time.Second, poll)
		ui.OnCleanup(func() { stopPoll() })
		ui.Dynamic(func() {
			if message := status.Get(); message != "" {
				chartMessage(message)
				ui.Button("重试").Style(flatControl()).Disabled(fetching.Get).OnClick(func() { status.Set(""); refresh() })
			}
		})
		ui.DynamicOn(func() bool { return history.Get() != nil }, func(loaded bool) {
			if !loaded {
				ui.DynamicOn(fetching.Get, func(active bool) {
					if active {
						chartMessage("正在加载…")
					}
				})
				return
			}
			ui.DynamicOn(entry.Get, func(selected scrapeHistoryEntry) {
				if selected.id != "" {
					scrapeSummary("预览恢复", "")
					loadExplorePart(selected, func(ctx context.Context, item scrapeHistoryEntry) (scrapeHistoryPreview, error) {
						var preview scrapeHistoryPreview
						err := call(ctx, scrapePath, map[string]any{"action": "historyPreview", "journalId": item.journal, "id": item.id}, &preview)
						return preview, err
					}, func(preview scrapeHistoryPreview) {
						scrapeHistoryDetails(preview)
						scrapeActions(func() {
							ui.Button("返回历史").Style(flatControl()).Disabled(busy.Get).OnClick(func() { entry.Set(scrapeHistoryEntry{}) })
							ui.Button(func() string {
								if busy.Get() {
									return "正在恢复…"
								}
								return "确认恢复"
							}).Disabled(func() bool { return busy.Get() || preview.Blocker != "" }).OnClick(func() { restore(preview.Token) })
						})
					})
					return
				}
				ui.Dynamic(func() {
					data := history.Get()
					scrapeSummary("标签历史", "保留最近 20 个批次；选择歌曲预览原来修改的字段后再恢复。")
					chartMessage(data.Message)
					for _, batch := range data.Batches {
						chartMessage(batch.Date)
						for _, track := range batch.Songs {
							ui.Button(scrapeJoin(track.Title, track.Artist)).Style(flatControl(), s.Width(s.Fill)).
								Disabled(func() bool { return data.Restoring || busy.Get() }).
								OnClick(func() { entry.Set(scrapeHistoryEntry{journal: batch.ID, id: track.ID}) })
						}
					}
				})
			})
		})
		ui.Button("关闭").Style(flatControl()).Disabled(busy.Get).OnClick(close)
	}, busy.Peek)
}

func scrapeHistoryDetails(data scrapeHistoryPreview) {
	snapshot := "曲库快照（未核对文件标签）"
	if data.FileSnapshotKnown {
		snapshot = "文件标签快照"
	}
	chartMessage(data.Date + " · " + snapshot)
	for _, change := range data.Changes {
		ui.Text(change.Label + "：" + change.Current + " → " + change.Historical).Style(s.Width(s.Fill))
	}
	if data.HistoricalLyrics != "" {
		ui.Text(data.HistoricalLyrics).Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	}
	chartMessage(data.CoverDescription)
	if data.HasHistoricalCover {
		loadExplorePart(data.Token, func(ctx context.Context, token int64) (*ui.Bitmap, error) {
			var reply struct{ Image []byte }
			if err := call(ctx, scrapePath, map[string]any{"action": "historyCover", "token": token}, &reply); err != nil {
				return nil, err
			}
			return decodeScrapeCover(reply.Image)
		}, func(bitmap *ui.Bitmap) {
			artworkTile(func() *ui.Bitmap { return bitmap }, "历史封面", 8, ui.Contain, s.Size(160))
		})
	}
	chartMessage(data.Blocker)
	chartMessage("恢复会写入文件；恢复前的实际标签和主封面将保存为新版本。")
}
