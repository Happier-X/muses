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
	TargetKey, TargetLabel, StatusDetail              string
	QualityKey, Quality, RequestedQuality             string
	ActualQuality, Warnings                           string
	HasLocalAudio                                     bool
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
		busy := ui.NewSignal(false)
		selected := ui.NewSignal[*downloadTask](nil)
		expanded := ui.NewSet[string]()
		actionError := ui.NewSignal("")
		result := ui.NewAsync(func() string { return downloadsPath }, func(ctx context.Context, path string) (downloadQueue, error) {
			request, stop := context.WithTimeout(ctx, 3*time.Second)
			defer stop()
			var data downloadQueue
			err := call(request, path, nil, &data)
			return data, err
		})
		queue := ui.NewMemoFunc(result.Get, func(a, b downloadQueue) bool {
			return a.Duplicate == b.Duplicate && a.MissingFavorites == b.MissingFavorites &&
				a.PreparingFavorites == b.PreparingFavorites && slices.Equal(a.Tasks, b.Tasks) &&
				a.ScrapeScheduled == b.ScrapeScheduled && a.ScrapeUploading == b.ScrapeUploading && slices.Equal(a.ScrapeUploads, b.ScrapeUploads)
		})
		refresh := func() {
			if !busy.Get() {
				ui.Refresh(result)
			}
		}
		view := ui.Current()
		var cancelPoll func()
		var poll func()
		poll = func() {
			refresh()
			cancelPoll = view.After(downloadPollInterval, poll)
		}
		cancelPoll = view.After(downloadPollInterval, poll)
		ui.OnCleanup(func() { cancelPoll() })
		change := func(action, id, value string) {
			if busy.Get() {
				return
			}
			busy.Set(true)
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
						busy.Set(false)
						refresh()
					}
				})
			}()
		}
		act := func(action, id string) { change(action, id, "") }
		ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 16), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Button("返回").Style(flatControl()).OnClick(router.Back)
			ui.Text("下载").Style(s.Grow(1), s.FontSize(18), s.FontWeight(s.Semibold))
			ui.Button("设置").Label("下载设置").Style(flatControl()).OnClick(func() { router.Push("/download-settings") })
			ui.Button("刷新").Style(flatControl()).Disabled(busy.Get).OnClick(refresh)
		})
		ui.Dynamic(func() { chartMessage(actionError.Get()) })
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Overflow(s.ScrollY), s.Padding(0, 16, 16, 16), s.Gap(8)).Children(func() {
			ui.Errored(func(err error, retry func()) {
				chartMessage(err.Error())
				ui.Button("重试").Style(flatControl()).OnClick(retry)
			}, func() {
				ui.Loading(func() { chartMessage("正在加载…") }, func() {
					ui.Watch(func() int { return len(queue.Get().ScrapeUploads) }, func(count, previous int) {
						if count < previous {
							select {
							case v.reload <- struct{}{}:
							default:
							}
						}
					})
					ui.Dynamic(func() {
						downloadQueueContent(queue.Get(), expanded, busy.Get, act, func(task downloadTask) { selected.Set(&task) })
					})
				})
			})
		})
		ui.DialogFor(selected, func(task *downloadTask, panel ui.Element) {
			stage := ui.NewSignal("")
			apply := func(action, value string) {
				selected.Set(nil)
				change(action, task.ID, value)
			}
			panel.Label("下载任务").Children(func() {
				ui.Text(task.Title).Style(s.FontSize(18), s.FontWeight(s.Semibold), s.MaxLines(2))
				ui.DynamicOn(stage.Get, func(mode string) {
					switch mode {
					case "remove":
						ui.Text("移出队列会停止该任务，已保存的文件会保留。").Style(s.MaxLines(3))
						ui.Button("确认移出").Disabled(busy.Get).OnClick(func() { apply("remove", "") })
					case "target", "quality":
						downloadTaskOptions(*task, mode, busy.Get, apply)
					default:
						ui.Button(func() string {
							if expanded.Has(task.ID) {
								return "收起详情"
							}
							return "查看详情"
						}).Style(flatControl()).OnClick(func() {
							expanded.Toggle(task.ID)
							selected.Set(nil)
						})
						if !task.Active && task.Status != "COMPLETED" {
							ui.Button("更改保存位置").Style(flatControl()).Disabled(busy.Get).OnClick(func() { stage.Set("target") })
							if task.HasLocalAudio {
								ui.Button("导出到本地").Style(flatControl()).Disabled(busy.Get).OnClick(func() { apply("export", "") })
							} else {
								ui.Button("更改下载品质").Style(flatControl()).Disabled(busy.Get).OnClick(func() { stage.Set("quality") })
							}
						}
						ui.Button("移出队列").Style(flatControl()).Disabled(busy.Get).OnClick(func() { stage.Set("remove") })
					}
				})
				ui.Button("关闭").Style(flatControl()).OnClick(func() { selected.Set(nil) })
			})
		})
	})
}

func downloadQueueContent(queue downloadQueue, expanded *ui.Set[string], busy func() bool, act func(string, string), more func(downloadTask)) {
	active := queue.ScrapeScheduled || slices.ContainsFunc(queue.Tasks, func(task downloadTask) bool { return task.Active })
	pending := slices.ContainsFunc(queue.Tasks, func(task downloadTask) bool { return task.Status != "COMPLETED" })
	label, action := "全部下载", "start"
	if active {
		label, action = "全部暂停", "pause"
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
		ui.Text(fmt.Sprintf("全部任务 · %d", len(queue.Tasks)+len(queue.ScrapeUploads))).Style(s.Grow(1), s.TextColor(s.Palette.TextMuted))
		ui.Button(label).Style(flatControl()).Disabled(func() bool { return busy() || !active && !pending }).
			OnClick(func() { act(action, "") })
	})
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		summary := fmt.Sprintf("%d 首未入库", queue.MissingFavorites)
		if queue.PreparingFavorites {
			summary = "正在准备…"
		} else if queue.MissingFavorites == 0 {
			summary = "已全部入库"
		}
		ui.Text(summary).Style(s.Grow(1), s.TextColor(s.Palette.TextMuted))
		ui.Button("下载我喜欢").Style(flatControl()).
			Disabled(func() bool { return busy() || queue.PreparingFavorites || queue.MissingFavorites == 0 }).
			OnClick(func() { act("favorites", "") })
	})
	if queue.Duplicate.ID != "" {
		ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(8), s.Radius(12), s.Background(s.Palette.Surface)).Children(func() {
			ui.Text("曲库中已有同曲").Style(s.FontWeight(s.Semibold))
			ui.Text(queue.Duplicate.Message).Style(s.Width(s.Fill))
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.Button("取消下载").Style(flatControl()).Disabled(busy).OnClick(func() { act("decline", queue.Duplicate.ID) })
				ui.Button("继续下载").Style(flatControl()).Disabled(busy).OnClick(func() { act("confirm", queue.Duplicate.ID) })
			})
		})
	}
	pendingUploads := len(queue.ScrapeUploads)
	for _, task := range queue.Tasks {
		if task.Status == "PENDING_UPLOAD" {
			pendingUploads++
		}
	}
	if pendingUploads > 0 {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text(fmt.Sprintf("待补传 · %d", pendingUploads)).Style(s.Grow(1), s.TextColor(s.Palette.TextMuted))
			ui.Button("全部补传").Style(flatControl()).
				Disabled(func() bool { return busy() || active || queue.ScrapeUploading != "" }).
				OnClick(func() { act("retryUploads", "") })
		})
		for _, task := range queue.ScrapeUploads {
			scrapeUploadRow(task, queue.ScrapeUploading != "", busy, act)
		}
	}
	if len(queue.Tasks) == 0 && len(queue.ScrapeUploads) == 0 {
		chartMessage("还没有下载任务")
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
				downloadTaskRow(task, expanded, busy, act, more)
			}
		}
	}
}

func scrapeUploadRow(task pendingScrapeUpload, uploading bool, busy func() bool, act func(string, string)) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Gap(6), s.Radius(12), s.Background(s.Palette.Surface)).Children(func() {
		ui.Text(task.Title).Style(s.FontWeight(s.Semibold), s.SingleLine(true))
		status := "刮削 · 本地已保存，待上传"
		if task.Uploading {
			status = "刮削 · 上传与核验中"
		} else if task.Queued {
			status = "刮削 · 等待上传"
		}
		ui.Text(status+" · "+task.Source).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		if task.Error != "" {
			ui.Text(task.Error).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		}
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			ui.Button("导出到本地").Style(flatControl()).
				Disabled(func() bool { return busy() || uploading || task.Queued }).
				OnClick(func() { act("exportScrapeUpload", task.ID) })
			ui.Button("补传").Style(flatControl()).
				Disabled(func() bool { return busy() || task.Queued || task.Uploading }).
				OnClick(func() { act("retryScrapeUpload", task.ID) })
		})
	})
}

var downloadStatusLabels = map[string]string{
	"WAITING": "等待下载", "PREPARING": "正在准备", "DOWNLOADING": "正在下载", "METADATA": "正在写入元数据",
	"SAVING": "正在保存", "UPLOADING": "正在上传", "PENDING_UPLOAD": "待补传",
	"PAUSED": "已暂停", "FAILED": "失败", "COMPLETED": "已完成",
}

func downloadTaskRow(task downloadTask, expanded *ui.Set[string], busy func() bool, act func(string, string), more func(downloadTask)) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Gap(6), s.Radius(12), s.Background(s.Palette.Surface)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Button("").Label(func() string {
				if expanded.Has(task.ID) {
					return "收起 " + task.Title + " 的下载详情"
				}
				return "查看 " + task.Title + " 的下载详情"
			}).Style(flatControl(), s.Grow(1), s.Width(0), s.Padding(0), s.Height(44)).
				OnClick(func() { expanded.Toggle(task.ID) }).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Text(task.Title).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.SingleLine(true))
					if subtitle := (song{Artist: task.Artist, Album: task.Album}).subtitle(); subtitle != "" {
						ui.Text(subtitle).Style(s.TextColor(s.Palette.TextMuted), s.FontSize(12), s.SingleLine(true))
					}
				})
			})
			if task.Status != "COMPLETED" {
				label, action := "继续", "start"
				switch {
				case task.Active:
					label, action = "暂停", "pause"
				case task.Status == "FAILED":
					label = "重试"
				case task.Status == "PENDING_UPLOAD":
					label = "补传"
				}
				ui.Button(label).Style(flatControl()).Disabled(busy).OnClick(func() { act(action, task.ID) })
			}
			ui.Button("⋯").Label(task.Title + "的下载操作").Style(flatControl()).OnClick(func() { more(task) })
		})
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
		ui.Text(status+" · "+quality).Style(s.TextColor(s.Palette.TextMuted), s.FontSize(12))
		knownProgress := task.TotalBytes > 0 && task.Status != "PREPARING" && task.Status != "METADATA" &&
			!(task.Status == "UPLOADING" && task.StatusDetail != "")
		progress := progressFraction(task.Bytes, task.TotalBytes)
		if task.Bytes > 0 {
			amount := downloadBytes(task.Bytes)
			if task.TotalBytes > 0 {
				amount += " / " + downloadBytes(task.TotalBytes)
			}
			if task.Active && knownProgress {
				amount += fmt.Sprintf(" · %.0f%%", progress*100)
			}
			ui.Text(amount).Style(s.TextColor(s.Palette.TextMuted), s.FontSize(12))
		}
		if task.Active && knownProgress {
			ui.ProgressBar(progress).Label(fmt.Sprintf("进度 %.0f%%", progress*100)).Style(s.Width(s.Fill), s.Height(4))
		} else if task.Active {
			ui.Spinner().Style(s.Size(16))
		}
		ui.DynamicOn(func() bool { return expanded.Has(task.ID) }, func(open bool) {
			if open {
				downloadTaskDetails(task)
			} else if task.TargetLabel != "" {
				ui.Text("保存到："+task.TargetLabel).Style(s.TextColor(s.Palette.TextMuted), s.FontSize(12), s.SingleLine(true))
			}
		})
		for _, detail := range []string{task.Error, task.Warnings} {
			if detail != "" {
				ui.Text(detail).Style(s.Width(s.Fill), s.MaxLines(3), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			}
		}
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
	lines := []string{quality}
	if task.TargetLabel != "" {
		lines = append(lines, "保存到："+task.TargetLabel)
	}
	if task.Location != "" {
		lines = append(lines, "文件位置："+task.Location)
	}
	ui.Text(strings.Join(lines, "\n")).Style(s.Width(s.Fill), s.MaxLines(6), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
}

func downloadTaskOptions(task downloadTask, action string, busy func() bool, apply func(string, string)) {
	loadExplorePart(downloadSettingsPath, func(ctx context.Context, path string) (downloadPreferences, error) {
		var prefs downloadPreferences
		err := call(ctx, path, nil, &prefs)
		return prefs, err
	}, func(prefs downloadPreferences) {
		options, selected := prefs.Targets, task.TargetKey
		if action == "quality" {
			options, selected = prefs.Qualities, task.QualityKey
		}
		ui.List(options, func(option downloadOption) string { return option.Key }, func(option downloadOption, _ ui.ListRow) {
			ui.Button(option.Label).Style(flatControl(), s.Width(s.Fill), s.Height(40)).
				Disabled(func() bool { return busy() || option.Key == selected }).
				OnClick(func() { apply(action, option.Key) })
		}).RowHeight(40).Style(s.Width(s.Fill), s.Height(min(240, len(options)*40)))
	})
}
