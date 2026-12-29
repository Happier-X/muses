package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"muses/mygo-client/internal/contract"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const downloadsPath = "/library/downloads"

func (v *screen) downloadsScreen(router *ui.Router, scroll *ui.ScrollState) {
	ui.DynamicOn(func() bool { return router.Path() == "/downloads" }, func(visible bool) {
		if !visible {
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		activeAction := ui.NewSignal("")
		busy := func() bool { return activeAction.Get() != "" }
		preparingFavorites := func() bool { return activeAction.Get() == "favorites" }
		feed := newDownloadFeed(busy, loadDownloadQueue)
		loaded := ui.NewMemo(func() bool { return feed.model.Get() != nil })
		view := ui.Current()
		selected := ui.NewSignal("")
		expanded := ui.NewSet[string]()
		playingID := ui.NewMemo(func() string {
			player := v.playerStatus()
			if player.IsPlaying {
				return player.SongID
			}
			return ""
		})
		actionError := ui.NewSignal("")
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
				data, err := changeDownload(request, action, id, value)
				view.Post(func() {
					if ctx.Err() == nil {
						if err != nil {
							actionError.Set(err.Error())
						} else if data.Message != "" {
							view.Toast(data.Message)
						}
						activeAction.Set("")
						feed.refresh()
					}
				})
			}()
		}
		act := func(action, id string) { change(action, id, "") }
		ui.Row().Style(s.Width(s.Fill), s.Height(52), s.Shrink(0), s.Padding(0, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
			mediaButton(func() string { return "返回" }, func() *ui.SVG { return backIcon }, 40, 22, func() bool { return false }, router.Back)
			ui.Text("下载").Style(s.Width(0), s.Grow(1), s.FontSize(20), s.FontWeight(s.Semibold))
		})
		ui.Dynamic(func() { chartMessage(actionError.Get()) })
		ui.Watch(func() int {
			if m := feed.model.Get(); m != nil {
				return len(m.queue.ScrapeUploads)
			}
			return 0
		}, func(count, previous int) {
			if count < previous {
				select {
				case v.reload <- struct{}{}:
				default:
				}
			}
		})
		ui.Column().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(840), s.Height(0), s.Grow(1), s.Padding(8, 16, 16), s.Gap(8)).Children(func() {
				ui.Dynamic(func() {
					if err := feed.loadError.Get(); err != "" {
						chartMessage(err)
						ui.Button("重试").Style(flatControl()).Disabled(func() bool { return busy() || feed.refreshing.Get() }).OnClick(feed.refresh)
					} else if !loaded.Get() {
						chartMessage("正在加载…")
					}
				})
				ui.DynamicOn(loaded.Get, func(ready bool) {
					if ready {
						list := downloadQueueContent(feed.model.Get, playingID.Get, expanded, busy, preparingFavorites, act, func(id string) { selected.Set(id) }, downloadCover)
						list.TrackScroll(scroll).PullToRefresh(feed.refreshing, feed.refresh)
					}
				})
			})
		})
		downloadTaskSheet(feed.model.Get, selected, expanded, busy, change, readDownloadPreferences)
	})
}

func downloadTaskSheet(model func() *downloadListModel, selected *ui.Signal[string], expanded *ui.Set[string],
	busy func() bool, change func(string, string, string), load func(context.Context, string) (downloadPreferences, error)) {
	safe := ui.Current().SafeArea()
	task := ui.NewMemo(func() downloadTask {
		if id := selected.Get(); id != "" && model() != nil {
			return model().task(id).withoutProgress()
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
		canEdit := func(mode string) bool {
			return canConfigure() && (mode != "quality" || !task.Get().HasLocalAudio)
		}
		// 轮询可能在选择期间改变任务状态。退出失效的子页，同时取消其配置读取。
		ui.Watch(func() bool {
			mode := stage.Get()
			return mode != "" && !canEdit(mode)
		}, func(unavailable, _ bool) {
			if unavailable {
				stage.Set("")
			}
		})
		ui.DialogBase(open, func(backdrop, panel ui.Element) {
			backdrop.Style(s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.End), s.Background(s.RGBA(0, 0, 0, .4)))
			panel.Label("下载任务").Style(s.Direction(s.Vertical), s.Width(s.Fill), s.MaxWidth(560), s.MaxHeight(s.Percent(85)),
				s.Overflow(s.Scroll), s.Background(s.Palette.Surface), s.Radius(24, 24, 0, 0), s.Padding(12, 12, 16), s.Gap(8),
				s.PaddingBottom(func() float32 { return 16 + safe.Get().Bottom }),
				songSheetMotion, s.Enter(s.Y(32), s.Opacity(0)), s.Exit(s.Y(32), s.Opacity(0))).Children(func() {
				type header struct{ title, artist, album, coverID string }
				ui.DynamicOn(func() header {
					t := task.Get()
					return header{t.Title, t.Artist, t.Album, t.CoverID}
				}, func(h header) {
					songActionHeader(song{ID: id, Title: h.title, Artist: h.artist, Album: h.album}, closeSheet, func() {
						coverTile(h.coverID, 44, 8, "♪")
					})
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
							return busy() || !canEdit(mode)
						}, apply, load)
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

func downloadHeader(header downloadListHeader, busy, preparingFavorites func() bool, act func(string, string)) {
	active, pending := header.active, header.pending
	label, action, icon := "全部下载", "start", downloadIcon
	if active {
		label, action, icon = "全部暂停", "pause", pauseIcon
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.PaddingLeft(12)).Children(func() {
		ui.Textf("全部任务 · %d", header.total).
			Style(s.Width(0), s.Grow(1), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		mediaButton(func() string { return label }, func() *ui.SVG { return icon }, 40, 20,
			func() bool { return busy() || !active && !pending }, func() { act(action, "") })
	})
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.Padding(8, 12), s.Radius(16),
		s.Background(s.Palette.Surface)).Children(func() {
		summary := func() string {
			switch {
			case preparingFavorites():
				return "正在准备…"
			case header.missingFavorites < 0:
				return "暂时无法读取曲库"
			case header.missingFavorites == 0:
				return "已全部入库"
			default:
				return fmt.Sprintf("%d 首未入库", header.missingFavorites)
			}
		}
		ui.Icon(downloadFavoriteIcon).Style(s.FontSize(24), s.Shrink(0), s.TextColor(s.Palette.TextMuted))
		ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(4)).Children(func() {
			ui.Text("下载我喜欢").Style(s.FontSize(15), s.FontWeight(s.Semibold))
			ui.Text(summary).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
		mediaButton(func() string { return "下载未入库的喜欢歌曲" }, func() *ui.SVG { return downloadIcon }, 40, 20,
			func() bool { return busy() || header.missingFavorites <= 0 }, func() { act("favorites", "") })
	})
	pendingUploads := header.pendingUploads
	if pendingUploads > 0 {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.PaddingLeft(12), s.PaddingTop(8)).Children(func() {
			ui.Textf("待补传 · %d", pendingUploads).
				Style(s.Width(0), s.Grow(1), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			mediaButton(func() string { return "全部补传" }, func() *ui.SVG { return uploadIcon }, 40, 20,
				func() bool { return busy() || active || header.uploading }, func() { act("retryUploads", "") })
		})
	}
}

func scrapeUploadRow(task pendingScrapeUpload, uploading bool, busy func() bool, act func(string, string)) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(4)).Children(func() {
		status := "刮削 · 本地已保存，待上传"
		if task.Uploading {
			status = "刮削 · 上传与核验中"
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
			ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(4)).Children(func() {
				ui.Text(task.Title).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.SingleLine(true))
				ui.Text(status+" · "+task.Source).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(2))
			})
			mediaButton(func() string { return "导出到本地 " + task.Title }, func() *ui.SVG { return downloadIcon }, 36, 18,
				func() bool { return busy() || task.Uploading }, func() { act("exportScrapeUpload", task.ID) })
			mediaButton(func() string { return "补传 " + task.Title }, func() *ui.SVG { return uploadIcon }, 36, 18,
				func() bool { return busy() || uploading || task.Queued }, func() { act("retryScrapeUpload", task.ID) })
		})
		if task.Error != "" {
			ui.Text(task.Error).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(s.Palette.Danger))
		}
	})
}

func downloadTaskRow(task downloadTask, progress func() downloadProgressText, playing func() bool, cover func() *ui.Bitmap, expanded *ui.Set[string], busy func() bool, act func(string, string), more func(string)) {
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
				36, 18, func() bool { return false }, func() { more(task.ID) })
		})
		ui.Column().Style(s.Width(s.Fill), s.PaddingLeft(coverSize+coverGap), s.Gap(4)).Children(func() {
			status := contract.DownloadStatus(task.Status).Label()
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
			ui.DynamicOn(func() bool { return progress().amount != "" }, func(show bool) {
				if show {
					ui.Text(func() string { return progress().amount }).Style(s.TextColor(s.Palette.TextMuted), s.FontSize(12))
				}
			})
			if task.Active {
				ui.ProgressBar(func() float64 { return progress().fraction }).Label(func() string {
					if label := progress().label; label != "" {
						return label
					}
					return status
				}).Style(s.Width(s.Fill), s.Height(4))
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

func downloadTaskDetails(task downloadTask) {
	quality := "所选：" + task.Quality
	switch {
	case task.ActualQuality != "":
		quality += " · 实际：" + task.ActualQuality
	case task.RequestedQuality != "" && task.RequestedQuality != task.Quality:
		quality += " · 请求：" + task.RequestedQuality + "（已降档，实际音质待核实）"
	case task.Status == "COMPLETED":
		quality += " · 实际音质未核实"
	}
	ui.Text(quality).Style(s.Width(s.Fill), s.MaxLines(2), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	downloadTaskTarget(task, true)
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

func downloadTaskOptions(task func() downloadTask, action string, busy func() bool, apply func(string, string),
	load func(context.Context, string) (downloadPreferences, error)) {
	loadExplorePart(downloadSettingsPath, load, func(prefs downloadPreferences) {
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
