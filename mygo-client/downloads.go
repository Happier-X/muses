package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const downloadsPath = "/library/downloads"
const downloadPollInterval = 4 * time.Second

type downloadTask struct {
	ID, Title, Artist, Album, Status, Error, Location string
	SongID, CoverID                                   string
	TargetKey, TargetLabel, StatusDetail              string
	QualityKey, Quality, RequestedQuality             string
	ActualQuality, Warnings, QualityWarning           string
	HasLocalAudio, TargetUnavailable                  bool
	Active                                            bool
	Bytes, TotalBytes                                 int64
}

type downloadDuplicate struct{ ID, Message string }
type pendingScrapeUpload struct {
	ID, Title, Source, Error string
	Queued, Uploading        bool
}

type downloadQueue struct {
	Tasks              []downloadTask
	Duplicate          downloadDuplicate
	MissingFavorites   int
	PreparingFavorites bool
	Message            string
	ScrapeScheduled    bool
	ScrapeUploading    string
	ScrapeUploads      []pendingScrapeUpload
}

func (v *screen) downloadsScreen(router *ui.Router) {
	ui.DynamicOn(func() bool { return router.Path() == "/downloads" }, func(visible bool) {
		if !visible {
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		activeAction := ui.NewSignal("")
		busy := func() bool { return activeAction.Get() != "" }
		preparingFavorites := func() bool { return activeAction.Get() == "favorites" }
		refreshing := ui.NewSignal(false)
		revision := ui.NewSignal(0)
		loaded := ui.NewSignal(false)
		loadError := ui.NewSignal("")
		selected := ui.NewSignal("")
		expanded := ui.NewSet[string]()
		playingID := ui.NewMemo(func() string {
			player := v.player.Get()
			if player.IsPlaying {
				return player.SongID
			}
			return ""
		})
		actionError := ui.NewSignal("")
		type queueResult struct {
			queue downloadQueue
			err   string
		}
		result := ui.NewAsync(revision.Get, func(ctx context.Context, _ int) (queueResult, error) {
			request, stop := context.WithTimeout(ctx, 3*time.Second)
			defer stop()
			var data downloadQueue
			err := call(request, downloadsPath, nil, &data)
			return queueResult{data, message(err)}, nil
		})
		queue := ui.NewSignalFunc(downloadQueue{}, func(a, b downloadQueue) bool {
			return a.Duplicate == b.Duplicate && a.MissingFavorites == b.MissingFavorites &&
				a.PreparingFavorites == b.PreparingFavorites && slices.Equal(a.Tasks, b.Tasks) &&
				a.ScrapeScheduled == b.ScrapeScheduled && a.ScrapeUploading == b.ScrapeUploading && slices.Equal(a.ScrapeUploads, b.ScrapeUploads)
		})
		ui.WatchFunc(result.Get, func(data, _ queueResult) {
			loadError.Set(data.err)
			if data.err == "" {
				queue.Set(data.queue)
				loaded.Set(true)
			}
			refreshing.Set(false)
		}, nil)
		refresh := func() {
			if busy() {
				refreshing.Set(false)
				return
			}
			refreshing.Set(true)
			revision.Set(revision.Get() + 1)
		}
		view := ui.Current()
		covers := make(map[string]*ui.Signal[*ui.Bitmap])
		ui.WatchFunc(queue.Get, func(data, _ downloadQueue) {
			active := make(map[string]struct{}, len(data.Tasks))
			for _, task := range data.Tasks {
				active[task.CoverID] = struct{}{}
			}
			for id := range covers {
				if _, exists := active[id]; !exists {
					delete(covers, id)
				}
			}
		}, nil)
		cover := func(id string) func() *ui.Bitmap {
			if id == "" {
				return func() *ui.Bitmap { return nil }
			}
			if bitmap := covers[id]; bitmap != nil {
				return bitmap.Get
			}
			bitmap := ui.NewSignal[*ui.Bitmap](nil)
			covers[id] = bitmap
			go func() {
				artwork, _ := fetchArtwork(ctx, id, false)
				view.Post(func() {
					if ctx.Err() == nil && covers[id] == bitmap {
						bitmap.Set(artwork.bitmap)
					}
				})
			}()
			return bitmap.Get
		}
		var cancelPoll func()
		var poll func()
		poll = func() {
			if activeAction.Peek() == "" && !refreshing.Peek() {
				revision.Set(revision.Peek() + 1)
			}
			cancelPoll = view.After(downloadPollInterval, poll)
		}
		cancelPoll = view.After(downloadPollInterval, poll)
		ui.OnCleanup(func() { cancelPoll() })
		change := func(action, id, value string) {
			if busy() {
				return
			}
			activeAction.Set(action)
			actionError.Set("")
			go func() {
				request := ctx
				if action != "target" && action != "export" && action != "exportScrapeUpload" {
					var stop context.CancelFunc
					request, stop = context.WithTimeout(ctx, 15*time.Second)
					defer stop()
				}
				body := map[string]string{"action": action}
				if id != "" {
					body["id"] = id
				}
				if value != "" {
					body["value"] = value
				}
				var data downloadQueue
				err := call(request, downloadsPath, body, &data)
				view.Post(func() {
					if ctx.Err() == nil {
						if err != nil {
							actionError.Set(err.Error())
						} else if data.Message != "" {
							view.Toast(data.Message)
						}
						activeAction.Set("")
						refresh()
					}
				})
			}()
		}
		act := func(action, id string) { change(action, id, "") }
		ui.Row().Style(s.Width(s.Fill), s.Height(52), s.Shrink(0), s.Padding(0, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
			mediaButton(func() string { return "返回" }, func() *ui.SVG { return backIcon }, 40, 22, func() bool { return false }, router.Back)
			ui.Text("下载").Style(s.Width(0), s.Grow(1), s.FontSize(20), s.FontWeight(s.Semibold))
			ui.Button("设置").Label("下载设置").Style(flatControl()).OnClick(func() { router.Push("/download-settings") })
			mediaButton(func() string { return "刷新下载队列" }, func() *ui.SVG { return refreshIcon }, 40, 20,
				func() bool { return busy() || refreshing.Get() }, refresh)
		})
		ui.Dynamic(func() { chartMessage(actionError.Get()) })
		ui.Watch(func() int { return len(queue.Get().ScrapeUploads) }, func(count, previous int) {
			if count < previous {
				select {
				case v.reload <- struct{}{}:
				default:
				}
			}
		})
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Direction(s.Vertical), s.Overflow(s.Scroll), s.Align(s.Center)).
			PullToRefresh(refreshing, refresh).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(840), s.Padding(8, 16, 16), s.Gap(8)).Children(func() {
				ui.Dynamic(func() {
					if err := loadError.Get(); err != "" {
						chartMessage(err)
						ui.Button("重试").Style(flatControl()).Disabled(func() bool { return busy() || refreshing.Get() }).OnClick(refresh)
					} else if !loaded.Get() {
						chartMessage("正在加载…")
					}
				})
				ui.DynamicOn(loaded.Get, func(ready bool) {
					if ready {
						ui.Dynamic(func() {
							downloadQueueContent(queue.Get(), playingID.Get, cover, expanded, busy, preparingFavorites, act, func(task downloadTask) { selected.Set(task.ID) })
						})
					}
				})
			})
		})
		downloadTaskSheet(queue.Get, cover, selected, expanded, busy, change)
	})
}

func downloadTaskSheet(queue func() downloadQueue, cover func(string) func() *ui.Bitmap, selected *ui.Signal[string], expanded *ui.Set[string], busy func() bool, change func(string, string, string)) {
	safe := ui.Current().SafeArea()
	task := ui.NewMemo(func() downloadTask {
		if id := selected.Get(); id != "" {
			tasks := queue().Tasks
			if index := slices.IndexFunc(tasks, func(task downloadTask) bool { return task.ID == id }); index >= 0 {
				return tasks[index]
			}
		}
		return downloadTask{}
	})
	ui.Watch(func() string { return task.Get().ID }, func(id, _ string) {
		if id == "" {
			selected.Set("")
		}
	})
	ui.DynamicOn(func() string { return task.Get().ID }, func(id string) {
		if id == "" {
			return
		}
		open, stage := ui.NewSignal(true), ui.NewSignal("")
		closeSheet := func() {
			if selected.Peek() == id {
				selected.Set("")
			}
		}
		ui.Watch(open.Get, func(visible, _ bool) {
			if !visible {
				closeSheet()
			}
		})
		apply := func(action, value string) {
			if !busy() && task.Get().ID == id {
				closeSheet()
				change(action, id, value)
			}
		}
		canConfigure := func() bool {
			current := task.Get()
			return current.ID == id && !current.Active && current.Status != "COMPLETED"
		}
		ui.DialogBase(open, func(backdrop, panel ui.Element) {
			backdrop.Style(s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.End), s.Background(s.RGBA(0, 0, 0, .4)))
			panel.Label("下载任务").Style(s.Direction(s.Vertical), s.Width(s.Fill), s.MaxWidth(560), s.MaxHeight(s.Percent(85)),
				s.Overflow(s.Scroll), s.Background(s.Palette.Surface), s.Radius(24, 24, 0, 0), s.Padding(12, 12, 16), s.Gap(8),
				s.PaddingBottom(func() float32 { return 16 + safe.Get().Bottom }),
				songSheetMotion, s.Enter(s.Y(32), s.Opacity(0)), s.Exit(s.Y(32), s.Opacity(0))).Children(func() {
				current := task.Peek()
				songActionHeader(song{ID: id, Title: current.Title, Artist: current.Artist, Album: current.Album}, closeSheet, func() {
					artworkTile(cover(current.CoverID), "♪", 8, ui.Cover, s.Size(44), s.Shrink(0))
				})
				ui.DynamicOn(stage.Get, func(mode string) {
					switch mode {
					case "target", "quality":
						title := "保存位置"
						if mode == "quality" {
							title = "下载品质"
						}
						ui.Text(title).Style(s.Padding(8, 12), s.FontWeight(s.Semibold))
						downloadTaskOptions(task.Get, mode, func() bool {
							return busy() || !canConfigure() || mode == "quality" && task.Get().HasLocalAudio
						}, apply)
					default:
						ui.Column().Style(s.Width(s.Fill), s.Radius(12), s.Background(s.Palette.Background)).Children(func() {
							ui.Button(func() string {
								if expanded.Has(id) {
									return "收起详情"
								}
								return "查看详情"
							}).Style(songActionStyle()).OnClick(func() {
								expanded.Toggle(id)
								closeSheet()
							})
							ui.DynamicOn(canConfigure, func(allowed bool) {
								if !allowed {
									return
								}
								ui.Button("更改保存位置").Style(songActionStyle()).Disabled(busy).OnClick(func() { stage.Set("target") })
								ui.DynamicOn(func() bool { return task.Get().HasLocalAudio }, func(saved bool) {
									if saved {
										ui.Button("导出到本地").Style(songActionStyle()).Disabled(busy).OnClick(func() { apply("export", "") })
									} else {
										ui.Button("更改下载品质").Style(songActionStyle()).Disabled(busy).OnClick(func() { stage.Set("quality") })
									}
								})
							})
							ui.Button("移出队列").Style(songActionStyle(), s.TextColor(s.Palette.Danger)).Disabled(busy).
								OnClick(func() { apply("remove", "") })
						})
						return
					}
					ui.Button("返回任务操作").Style(songActionStyle()).OnClick(func() { stage.Set("") })
				})
			})
		})
	})
}

var downloadIcon = playbackIcon("M11 3h2v9l3.5-3.5 1.5 1.5-6 6-6-6 1.5-1.5L11 12z M4 16h2v4h12v-4h2v6H4z")
var uploadIcon = playbackIcon("M11 7.8V16h2V7.8l3.5 3.5 1.5-1.5-6-6-6 6 1.5 1.5z M4 16h2v4h12v-4h2v6H4z")
var downloadFavoriteIcon = playbackIcon("M12 21.2 3.8 13A5.3 5.3 0 0 1 12 6.4 5.3 5.3 0 0 1 20.2 13z")

func downloadQueueContent(queue downloadQueue, playingID func() string, cover func(string) func() *ui.Bitmap, expanded *ui.Set[string], busy, preparingFavorites func() bool, act func(string, string), more func(downloadTask)) {
	active := queue.ScrapeScheduled || slices.ContainsFunc(queue.Tasks, func(task downloadTask) bool { return task.Active })
	pending := slices.ContainsFunc(queue.Tasks, func(task downloadTask) bool { return task.Status != "COMPLETED" })
	label, action, icon := "全部下载", "start", downloadIcon
	if active {
		label, action, icon = "全部暂停", "pause", pauseIcon
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.PaddingLeft(12)).Children(func() {
		ui.Text(fmt.Sprintf("全部任务 · %d", len(queue.Tasks)+len(queue.ScrapeUploads))).
			Style(s.Width(0), s.Grow(1), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		mediaButton(func() string { return label }, func() *ui.SVG { return icon }, 40, 20,
			func() bool { return busy() || !active && !pending }, func() { act(action, "") })
	})
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.Padding(8, 12), s.Radius(16),
		s.Background(s.Palette.Surface)).Children(func() {
		summary := func() string {
			switch {
			case preparingFavorites() || queue.PreparingFavorites:
				return "正在准备…"
			case queue.MissingFavorites == 0:
				return "已全部入库"
			default:
				return fmt.Sprintf("%d 首未入库", queue.MissingFavorites)
			}
		}
		ui.Icon(downloadFavoriteIcon).Style(s.FontSize(24), s.Shrink(0), s.TextColor(s.Palette.TextMuted))
		ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(4)).Children(func() {
			ui.Text("下载我喜欢").Style(s.FontSize(15), s.FontWeight(s.Semibold))
			ui.Text(summary).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
		mediaButton(func() string { return "下载未入库的喜欢歌曲" }, func() *ui.SVG { return downloadIcon }, 40, 20,
			func() bool { return busy() || queue.PreparingFavorites || queue.MissingFavorites == 0 }, func() { act("favorites", "") })
	})
	pendingUploads := len(queue.ScrapeUploads)
	for _, task := range queue.Tasks {
		if task.Status == "PENDING_UPLOAD" {
			pendingUploads++
		}
	}
	if pendingUploads > 0 {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.PaddingLeft(12), s.PaddingTop(8)).Children(func() {
			ui.Text(fmt.Sprintf("待补传 · %d", pendingUploads)).
				Style(s.Width(0), s.Grow(1), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			mediaButton(func() string { return "全部补传" }, func() *ui.SVG { return uploadIcon }, 40, 20,
				func() bool { return busy() || active || queue.ScrapeUploading != "" }, func() { act("retryUploads", "") })
		})
		for _, task := range queue.ScrapeUploads {
			scrapeUploadRow(task, queue.ScrapeUploading != "", busy, act)
		}
	}
	if len(queue.Tasks) == 0 && len(queue.ScrapeUploads) == 0 {
		ui.Text("还没有下载任务").Style(s.Width(s.Fill), s.Padding(64, 0), s.TextAlign(s.Center),
			s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	}
	var groups [3][]downloadTask
	for _, task := range queue.Tasks {
		switch {
		case task.Active:
			groups[0] = append(groups[0], task)
		case task.Status == "COMPLETED":
			groups[2] = append(groups[2], task)
		default:
			groups[1] = append(groups[1], task)
		}
	}
	for i, label := range []string{"进行中", "待处理", "已完成"} {
		if tasks := groups[i]; len(tasks) > 0 {
			ui.Text(fmt.Sprintf("%s · %d", label, len(tasks))).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			for _, task := range tasks {
				downloadTaskRow(task, func() bool { return task.SongID != "" && task.SongID == playingID() }, cover(task.CoverID), expanded, busy, act, more)
			}
		}
	}
}

func scrapeUploadRow(task pendingScrapeUpload, uploading bool, busy func() bool, act func(string, string)) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(4)).Children(func() {
		status := "刮削 · 本地已保存，待上传"
		if task.Uploading {
			status = "刮削 · 上传与核验中"
		} else if task.Queued {
			status = "刮削 · 等待上传"
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
			ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(4)).Children(func() {
				ui.Text(task.Title).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.SingleLine(true))
				ui.Text(status+" · "+task.Source).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(2))
			})
			mediaButton(func() string { return "导出到本地 " + task.Title }, func() *ui.SVG { return downloadIcon }, 36, 18,
				func() bool { return busy() || uploading || task.Queued }, func() { act("exportScrapeUpload", task.ID) })
			mediaButton(func() string { return "补传 " + task.Title }, func() *ui.SVG { return uploadIcon }, 36, 18,
				func() bool { return busy() || uploading || task.Queued }, func() { act("retryScrapeUpload", task.ID) })
		})
		if task.Error != "" {
			ui.Text(task.Error).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(s.Palette.Danger))
		}
	})
}

var downloadStatusLabels = map[string]string{
	"WAITING": "等待下载", "PREPARING": "正在准备", "DOWNLOADING": "正在下载", "METADATA": "正在写入元数据",
	"SAVING": "正在保存", "UPLOADING": "正在上传", "PENDING_UPLOAD": "待补传",
	"PAUSED": "已暂停", "FAILED": "失败", "COMPLETED": "已完成",
}

func downloadTaskRow(task downloadTask, playing func() bool, cover func() *ui.Bitmap, expanded *ui.Set[string], busy func() bool, act func(string, string), more func(downloadTask)) {
	const coverSize, coverGap = 44, 10
	ui.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Gap(6), s.Radius(12), s.Background(s.Palette.Surface)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Button("").Label(func() string {
				if expanded.Has(task.ID) {
					return "收起 " + task.Title + " 的下载详情"
				}
				return "查看 " + task.Title + " 的下载详情"
			}).Style(flatControl(), s.Grow(1), s.Width(0), s.Padding(0), s.Height(coverSize)).
				OnClick(func() { expanded.Toggle(task.ID) }).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(coverGap), s.Align(s.Center)).Children(func() {
					artworkTile(cover, "♪", 8, ui.Cover, s.Size(coverSize), s.Shrink(0))
					ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(4)).Children(func() {
						repeatingText(task.Title, 15, 20, func() s.Color { return s.Palette.Text }, playing, s.Width(s.Fill), s.FontWeight(s.Semibold))
						var subtitle []string
						for _, part := range []string{task.Artist, task.Album} {
							if strings.TrimSpace(part) != "" {
								subtitle = append(subtitle, part)
							}
						}
						if len(subtitle) > 0 {
							songRowText(strings.Join(subtitle, " · "), 12, 16, func() s.Color { return s.Palette.TextMuted }, playing, s.Width(s.Fill))
						}
					})
				})
			})
			if task.Status != "COMPLETED" {
				label, action, icon := "下载", "start", downloadIcon
				switch {
				case task.Active:
					label, action, icon = "暂停", "pause", pauseIcon
				case task.Status == "PAUSED":
					label = "继续"
				case task.Status == "FAILED":
					label, icon = "重试", refreshIcon
				case task.Status == "PENDING_UPLOAD":
					label, icon = "补传", refreshIcon
				}
				mediaButton(func() string { return label + " " + task.Title }, func() *ui.SVG { return icon },
					36, 18, busy, func() { act(action, task.ID) })
			}
			mediaButton(func() string { return task.Title + "的更多下载操作" }, func() *ui.SVG { return moreIcon },
				36, 18, func() bool { return false }, func() { more(task) })
		})
		ui.Column().Style(s.Width(s.Fill), s.PaddingLeft(coverSize+coverGap), s.Gap(4)).Children(func() {
			status := downloadStatusLabels[task.Status]
			if task.StatusDetail != "" {
				status = task.StatusDetail
			}
			quality := task.ActualQuality
			if quality == "" {
				quality = "所选" + task.Quality
				if task.Status == "COMPLETED" {
					quality = "音质未核实"
				}
			}
			statusColor := s.Palette.TextMuted
			switch {
			case task.Status == "FAILED":
				statusColor = s.Palette.Danger
			case task.Active || task.Status == "COMPLETED":
				statusColor = s.Palette.Accent
			}
			ui.Text(status+" · "+quality).Style(s.TextColor(statusColor), s.FontSize(12))
			knownProgress := task.TotalBytes > 0 && task.Status != "PREPARING" && task.Status != "METADATA" &&
				!(task.Status == "UPLOADING" && task.StatusDetail != "")
			progress := progressFraction(task.Bytes, task.TotalBytes)
			if task.Bytes > 0 {
				amount := downloadBytes(task.Bytes)
				if task.TotalBytes > 0 {
					amount += " / " + downloadBytes(task.TotalBytes)
				}
				if task.Active && knownProgress {
					amount += fmt.Sprintf(" · %d%%", int(progress*100))
				}
				ui.Text(amount).Style(s.TextColor(s.Palette.TextMuted), s.FontSize(12))
			}
			if task.Active {
				label := status
				if knownProgress {
					label = fmt.Sprintf("进度 %d%%", int(progress*100))
				} else {
					progress = -1
				}
				ui.ProgressBar(progress).Label(label).Style(s.Width(s.Fill), s.Height(4))
			}
			ui.DynamicOn(func() bool { return expanded.Has(task.ID) }, func(open bool) {
				if open {
					downloadTaskDetails(task)
				} else {
					downloadTaskTarget(task, false)
				}
			})
			for _, detail := range []string{task.Error, task.QualityWarning} {
				if detail != "" {
					ui.Text(detail).Style(s.Width(s.Fill), s.MaxLines(3), s.FontSize(12), s.TextColor(s.Palette.Danger))
				}
			}
			for _, warning := range strings.Split(task.Warnings, "\n") {
				if warning != "" && warning != task.QualityWarning {
					ui.Text(warning).Style(s.Width(s.Fill), s.MaxLines(3), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				}
			}
		})
	})
}

func downloadBytes(n int64) string {
	units := [...]string{"B", "KB", "MB", "GB", "TB"}
	value := float64(n)
	unit := 0
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", value, units[unit])
}

func downloadTaskDetails(task downloadTask) {
	quality := "所选品质：" + task.Quality
	switch {
	case task.ActualQuality != "":
		quality += " · 实际：" + task.ActualQuality
	case task.RequestedQuality != "" && task.RequestedQuality != task.Quality:
		quality += " · 请求：" + task.RequestedQuality + "（已降档）"
	case task.Status == "COMPLETED":
		quality += " · 实际音质未核实"
	}
	ui.Text(quality).Style(s.Width(s.Fill), s.MaxLines(2), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	downloadTaskTarget(task, true)
	if task.Location != "" {
		ui.Text("文件位置："+task.Location).Style(s.Width(s.Fill), s.MaxLines(3), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	}
}

func downloadTaskTarget(task downloadTask, expanded bool) {
	if task.TargetLabel == "" {
		return
	}
	label := "保存到：" + task.TargetLabel
	color := s.Palette.TextMuted
	size, lines := float32(12), 1
	if expanded {
		size, lines = 13, 2
	}
	if task.TargetUnavailable {
		color = s.Palette.Danger
		if expanded {
			label += "（音源已删除）"
		} else {
			label += "（已失效）"
		}
	}
	ui.Text(label).Style(s.Width(s.Fill), s.MaxLines(lines), s.FontSize(size), s.TextColor(color))
}

func downloadTaskOptions(task func() downloadTask, action string, busy func() bool, apply func(string, string)) {
	loadExplorePart(downloadSettingsPath, func(ctx context.Context, path string) (downloadPreferences, error) {
		var prefs downloadPreferences
		err := call(ctx, path, nil, &prefs)
		return prefs, err
	}, func(prefs downloadPreferences) {
		options := prefs.Targets
		selected := func() string {
			if key := task().TargetKey; key != "" {
				return key
			}
			return prefs.Target
		}
		if action == "quality" {
			options = prefs.Qualities
			selected = func() string { return task().QualityKey }
		}
		if len(options) == 0 {
			ui.Text("暂无可选项目").Style(s.Padding(8, 12), s.TextColor(s.Palette.TextMuted))
			return
		}
		ui.List(options, func(option downloadOption) string { return option.Key }, func(option downloadOption, _ ui.ListRow) {
			chosen := func() bool { return option.Key == selected() }
			ui.Button("").Label(option.Label).Checked(chosen).Style(songActionStyle()).
				Disabled(busy).OnClick(func() {
				if !chosen() || (action == "target" && task().TargetKey == "") {
					apply(action, option.Key)
				}
			}).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(option.Label).Style(s.Width(0), s.Grow(1), s.SingleLine(true))
					ui.Text("✓").Hidden(func() bool { return !chosen() }).Style(s.TextColor(s.Palette.Accent))
				})
			})
		}).RowHeight(46).Style(s.Width(s.Fill), s.Height(min(230, len(options)*46)))
	})
}
