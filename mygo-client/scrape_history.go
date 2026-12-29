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

func readScrapeHistory(ctx context.Context) (scrapeHistory, error) {
	var data scrapeHistory
	err := call(ctx, scrapePath, map[string]any{"action": "history"}, &data)
	if err == nil && data.Batches == nil {
		data.Batches, err = readScrapeBatches(ctx)
	}
	return data, err
}

// 只取消历史读取，切到后台不打断已提交的标签恢复。
func watchScrapeHistory(submitting, fetching *ui.Signal[bool], read func(context.Context) (scrapeHistory, error), apply func(scrapeHistory, error)) func() {
	view := ui.Current()
	hidden := view.WindowHidden()
	paused := func() bool { return hidden.Get() || submitting.Get() }
	type snapshot struct {
		data scrapeHistory
		err  error
	}
	result := ui.NewAsync(paused, func(ctx context.Context, skip bool) (*snapshot, error) {
		if skip {
			return nil, nil
		}
		request, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		data, err := read(request)
		return &snapshot{data, err}, nil
	})
	refresh := func() {
		if !hidden.Peek() && !submitting.Peek() {
			fetching.Set(true)
			ui.Refresh(result)
		}
	}
	ui.Watch(paused, func(skip, _ bool) { fetching.Set(!skip) })
	ui.Watch(result.Get, func(r, _ *snapshot) {
		if r == nil || hidden.Peek() || submitting.Peek() {
			return
		}
		fetching.Set(false)
		if r.err == nil && r.data.Restoring {
			ui.OnCleanup(view.After(time.Second, refresh))
		}
		apply(r.data, r.err)
	})
	return refresh
}

// Windows 同步完成恢复，历史版本号可能不变。安卓会先返回恢复中。
func finishHistoryRestore(data scrapeHistory, busy *ui.Signal[bool], entry *ui.Signal[scrapeHistoryEntry], syncBatch func()) {
	if busy.Peek() && !data.Restoring {
		entry.Set(scrapeHistoryEntry{})
		busy.Set(false)
		syncBatch()
	}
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
		submitting := ui.NewSignal(false)
		loadError := ui.NewSignal("")
		refresh := watchScrapeHistory(submitting, fetching, readScrapeHistory, func(data scrapeHistory, err error) {
			if err != nil {
				loadError.Set(err.Error())
				return
			}
			loadError.Set("")
			history.Set(&data)
			finishHistoryRestore(data, busy, entry, syncBatch)
		})
		restore := func(token int64) {
			if busy.Peek() {
				return
			}
			busy.Set(true)
			submitting.Set(true)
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
					submitting.Set(false)
					if err != nil {
						busy.Set(false)
						status.Set(err.Error())
						return
					}
					finishHistoryRestore(data, busy, entry, syncBatch)
				})
			}()
		}
		ui.Dynamic(func() {
			if message := loadError.Get(); message != "" {
				chartMessage(message)
				ui.Button("重试").Style(flatControl()).Disabled(fetching.Get).OnClick(refresh)
			} else if message := status.Get(); message != "" {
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
