package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"
)

const scrapePath = "/library/scrape"

type scrapeReviewSelection struct {
	ID    string
	Queue []string
}

type scrapeCandidate struct {
	ID, Title, Artist, Album, CurrentTitle       string
	ResolvedTitle, ResolvedArtist, ResolvedAlbum string
	CoverURL, Confidence                         string
	HasCurrentLyrics, HasCurrentCover            bool
	Fields, CheckedFields, FailedRequests        []string
}

type scrapeMissingSong struct{ ID, Title string }

type scrapeUndo struct {
	ID, Summary                 string
	SongCount, UnconfirmedCount int
}
type scrapeWriteResult struct {
	ID, Title, Status, FileCode, Detail string
	CoverSkipped                        bool
}

type scrapeSnapshot struct {
	QueueIDs                                                       []string
	Stage, Error, CurrentItem, ThrottleMessage, JournalID, Summary string
	Current, Total, RollbackCount, Remaining                       int
	Revision                                                       int64
	Undoing                                                        bool
	PendingUndo                                                    *scrapeUndo
	Tracks                                                         []song
	Candidates                                                     []scrapeCandidate
	Unmatched, NetworkFailed                                       []scrapeMissingSong
	ReviewFirstID                                                  string
	ReviewQueue                                                    []string
	Results                                                        []scrapeWriteResult
}

var scrapeFields = []struct{ key, label string }{
	{"title", "标题"}, {"artist", "歌手"}, {"album", "专辑"}, {"cover", "封面"}, {"lyrics", "歌词"},
}

func (v *screen) scrapeScreen(router *ui.Router, scroll *ui.ScrollState, openReview func(scrapeReviewSelection)) {
	ui.DynamicOn(func() bool { return router.Path() == "/scrape" }, func(visible bool) {
		if !visible {
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		view := ui.Current()
		state := ui.NewSignal[*scrapeSnapshot](nil)
		busy := ui.NewSignal(false)
		refreshing := ui.NewSignal(true)
		status := ui.NewSignal("")
		discard := ui.NewSignal[*scrapeUndo](nil)
		selection := ui.NewSignal[*struct{}](nil)
		history := ui.NewSignal[*struct{}](nil)
		expanded := ui.NewSignal("")
		var send func(map[string]any)
		send = func(body map[string]any) {
			if busy.Peek() || ctx.Err() != nil {
				return
			}
			busy.Set(true)
			if body != nil {
				status.Set("")
			}
			go func() {
				request, stop := context.WithTimeout(ctx, 15*time.Second)
				defer stop()
				var data scrapeSnapshot
				var args any
				if body != nil {
					args = body
				}
				err := call(request, scrapePath, args, &data)
				if err == nil && data.Stage == "queue" {
					if data.QueueIDs != nil {
						data.Tracks, err = readScrapeTracks(request, data.QueueIDs)
					}
					batches, loadErr := readScrapeBatches(request)
					if loadErr == nil {
						data.RollbackCount = len(batches)
					} else if data.Error == "" {
						data.Error = "标签历史读取失败，队列仍可使用"
					}
				}
				view.Post(func() {
					if ctx.Err() != nil {
						return
					}
					busy.Set(false)
					refreshing.Set(false)
					if err != nil {
						status.Set(err.Error())
						if body != nil {
							send(nil)
						}
						return
					}
					previous := state.Peek()
					if data.Stage == "result" && (previous == nil || previous.Stage != "result") || previous != nil &&
						(previous.Stage == "writing" && data.Stage != "writing" || previous.Undoing && !data.Undoing) {
						select {
						case v.reload <- struct{}{}:
						default:
						}
					}
					state.Set(&data)
					if data.ReviewFirstID != "" {
						openReview(scrapeReviewSelection{ID: data.ReviewFirstID, Queue: data.ReviewQueue})
					}
				})
			}()
		}
		act := func(action, id string) { send(map[string]any{"action": action, "id": id}) }
		refresh := func() { act("refreshQueue", "") }
		view.Post(refresh)
		var stopPoll func()
		var poll func()
		poll = func() {
			if data := state.Peek(); data != nil && (data.Stage == "matching" || data.Stage == "writing" || data.Undoing) {
				send(nil)
			}
			stopPoll = view.After(time.Second, poll)
		}
		stopPoll = view.After(time.Second, poll)
		ui.OnCleanup(func() { stopPoll() })
		toolTopBar(router, "刮削", nil, nil)
		ui.Dynamic(func() { scrapeNotice(status.Get(), func() { status.Set("") }) })
		block := func() bool {
			data := state.Get()
			return busy.Get() || data != nil && data.Undoing
		}
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Padding(0, 16, 16, 16), s.Gap(8)).Children(func() {
			ui.Dynamic(func() {
				data := state.Get()
				if data == nil {
					refreshablePlaceholder(refreshing, refresh, func() string { return "" }, func() string { return "" })
					return
				}
				scrapeNotice(data.Error, func() { act("dismissError", "") })
				switch data.Stage {
				case "queue":
					if data.RollbackCount > 0 {
						ui.Button(fmt.Sprintf("标签历史 · %d 个批次", data.RollbackCount)).Style(flatControl()).Disabled(block).
							OnClick(func() { history.Set(&struct{}{}) })
					}
					if undo := data.PendingUndo; undo != nil {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
							ui.Text(undo.Summary).Style(s.Width(0), s.Grow(1), s.FontSize(13))
							label := "恢复标签"
							if data.Undoing {
								label = "正在恢复…"
							}
							ui.Button(label).Style(flatControl()).Disabled(block).OnClick(func() { act("undo", undo.ID) })
							ui.Button("忽略").Style(flatControl()).Disabled(block).OnClick(func() { discard.Set(undo) })
						})
					}
					scrapeQueueContent(data.Tracks, scroll, block, act, func(element ui.Element) { element.PullToRefresh(refreshing, refresh) })
				case "matching":
					message := data.ThrottleMessage
					if message == "" {
						message = "停止后保留已完成的匹配，未处理歌曲仍在队列中"
					}
					scrapeProgress(func() {
						scrapeSummary(fmt.Sprintf("已完成 %d / %d 首", data.Current, data.Total), message)
						chartMessage(data.CurrentItem)
						ui.ProgressBar(float64(data.Current)/float64(max(1, data.Total))).Style(s.Width(s.Fill), s.Height(4))
						ui.Button("停止匹配").Style(flatControl()).Disabled(block).OnClick(func() { act("stop", "") })
					})
				case "preview":
					scrapePreviewContent(data, scroll, expanded, block, act, send, func() { selection.Set(&struct{}{}) }, func(id string) {
						openReview(scrapeReviewSelection{ID: id})
					})
				case "writing":
					scrapeProgress(func() {
						ui.Spinner().Style(s.Size(28))
						scrapeSummary(fmt.Sprintf("正在应用 %d 首歌曲", data.Total), "正在更新曲库与音频文件，请稍候")
						ui.Button("停止写回").Style(flatControl()).Disabled(block).OnClick(func() { act("stopWriteback", "") })
					})
				case "result":
					scrapeWritebackResult(data, scroll, block, act)
				}
			})
		})
		ui.DialogFor(discard, func(undo *scrapeUndo, panel ui.Element) {
			panel.Label("忽略撤销记录").Children(func() {
				scrapeSummary("忽略撤销记录", "忽略后不再显示当前快捷恢复入口，已经归档的历史版本不受影响。确定忽略吗？")
				scrapeActions(func() {
					ui.Button("取消").Style(flatControl()).OnClick(func() { discard.Set(nil) })
					ui.Button("忽略").Disabled(block).OnClick(func() { discard.Set(nil); act("discardPendingUndo", undo.ID) })
				})
			})
		})
		toolActionSheet(selection, "批量选择变更", func(_ *struct{}, close func()) {
			ui.Dynamic(func() {
				if data := state.Get(); data != nil && data.Stage == "preview" {
					scrapeSelectionSheet(data, block, send, close)
				}
			})
		})
		scrapeHistorySheet(history, func() {
			select {
			case v.reload <- struct{}{}:
			default:
			}
			send(nil)
		})
	})
}

func scrapeNotice(message string, dismiss func()) {
	if message == "" {
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(message).Style(s.Width(0), s.Grow(1), s.FontSize(13))
		ui.Button("知道了").Style(flatControl()).OnClick(dismiss)
	})
}

func scrapeSummary(title, description string) {
	ui.Text(title).Style(s.Width(s.Fill), s.FontSize(17), s.FontWeight(s.Semibold))
	if description != "" {
		chartMessage(description)
	}
}

func scrapeActions(content func()) {
	ui.Row().Style(s.Width(s.Fill), s.Shrink(0), s.Align(s.Center), s.Gap(8)).Children(content)
}

func scrapeProgress(content func()) {
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Justify(s.Center), s.Align(s.Center), s.Padding(16), s.Gap(12)).Children(content)
}

func scrapeScroll(scroll *ui.ScrollState, content func()) ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Overflow(s.Scroll), s.Gap(10)).TrackScroll(scroll).Children(content)
}

func scrapeJoin(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return strings.TrimSpace(part) == "" }), " · ")
}

func scrapeSongTitle(title, subtitle string) {
	ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(3)).Children(func() {
		ui.Text(title).Style(s.Width(s.Fill), s.SingleLine(true))
		if subtitle != "" {
			ui.Text(subtitle).Style(s.Width(s.Fill), s.SingleLine(true), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		}
	})
}

func scrapeQueueContent(tracks []song, scroll *ui.ScrollState, busy func() bool, act func(string, string), bindRefresh func(ui.Element)) {
	if len(tracks) == 0 {
		libraryRefreshPlaceholder(func() string { return "空空如也~" }, bindRefresh)
		return
	}
	scrapeSummary(fmt.Sprintf("待匹配 · %d 首", len(tracks)), "匹配后核对，应用时才保存")
	list := ui.List(tracks, func(track song) string { return track.ID }, func(track song, _ ui.ListRow) {
		ui.Row().Style(s.Width(s.Fill), s.Height(60), s.Align(s.Center), s.Gap(10)).Children(func() {
			coverID := ""
			if track.HasCover {
				coverID = track.ID
			}
			coverTile(coverID, 44, 8, "♪")
			scrapeSongTitle(track.Title, scrapeJoin(track.Artist, track.Album))
			ui.Button("移出").Label("移出队列 " + track.Title).Style(flatControl()).Disabled(busy).
				OnClick(func() { act("remove", track.ID) })
		})
	}).RowHeight(60).Style(s.Width(s.Fill), s.Height(0), s.Grow(1))
	list.TrackScroll(scroll)
	bindRefresh(list.Element)
	scrapeActions(func() {
		ui.Button("清空队列").Style(flatControl(), s.Width(0), s.Grow(1)).Disabled(busy).OnClick(func() { act("clear", "") })
		ui.Button(fmt.Sprintf("开始匹配（%d 首）", len(tracks))).Style(s.Width(0), s.Grow(2)).Disabled(busy).OnClick(func() { act("start", "") })
	})
}

func scrapePreviewContent(data *scrapeSnapshot, scroll *ui.ScrollState, expanded *ui.Signal[string], busy func() bool, act func(string, string), send func(map[string]any), choose func(), openReview func(string)) {
	selected := make(map[string][]string)
	pending := make(map[string]bool)
	fieldCount, availableCount := 0, 0
	for _, item := range data.Candidates {
		pending[item.ID] = true
		availableCount += len(item.Fields)
		if len(item.CheckedFields) > 0 {
			selected[item.ID] = item.CheckedFields
			fieldCount += len(item.CheckedFields)
		}
	}
	for _, item := range data.Unmatched {
		pending[item.ID] = true
	}
	for _, item := range data.NetworkFailed {
		pending[item.ID] = true
	}
	scrapeScroll(scroll, func() {
		scrapeSummary("匹配结果", fmt.Sprintf("候选 %d · 未匹配 %d · 失败 %d", len(data.Candidates), len(data.Unmatched), len(data.NetworkFailed)))
		if len(pending) == 0 {
			scrapeSummary("暂无可核对结果", "返回队列可继续匹配尚未处理的歌曲。")
		} else {
			scrapeActions(func() {
				ui.Button("批量选择").Style(flatControl()).Disabled(func() bool { return busy() || availableCount == 0 }).OnClick(choose)
				ui.Button(fmt.Sprintf("逐首核对（%d）", len(pending))).Style(flatControl()).Disabled(busy).
					OnClick(func() { send(map[string]any{"action": "startReviewQueue", "revision": data.Revision}) })
			})
		}
		for _, item := range data.Candidates {
			scrapeCandidateRow(item, data.Revision, expanded, busy, send, openReview)
		}
		if len(data.Unmatched) > 0 {
			scrapeSummary(fmt.Sprintf("未找到匹配 · %d 首", len(data.Unmatched)), "修改搜索词或重新匹配")
			scrapeRetryRows(data.Unmatched, busy, act, openReview)
		}
		if len(data.NetworkFailed) > 0 {
			scrapeSummary(fmt.Sprintf("请求失败（%d 首）", len(data.NetworkFailed)), "网络异常或服务繁忙，请稍后重试。")
			ui.Button("重试这些歌曲").Style(flatControl()).Disabled(busy).OnClick(func() { act("retryThrottled", "") })
			scrapeRetryRows(data.NetworkFailed, busy, act, openReview)
		}
	})
	label := "应用变更"
	if len(selected) == 0 {
		chartMessage("尚未选择变更")
	} else {
		chartMessage(fmt.Sprintf("已选 %d 首 · %d 项变更", len(selected), fieldCount))
		label = fmt.Sprintf("应用到 %d 首", len(selected))
	}
	scrapeActions(func() {
		ui.Button("返回队列").Style(flatControl(), s.Width(0), s.Grow(1)).Disabled(busy).OnClick(func() { act("queue", "") })
		ui.Button(label).Style(s.Width(0), s.Grow(2)).Disabled(func() bool { return busy() || len(selected) == 0 }).OnClick(func() {
			send(map[string]any{"action": "apply", "revision": data.Revision, "fields": selected})
		})
	})
}

func scrapeCandidateRow(item scrapeCandidate, revision int64, expanded *ui.Signal[string], busy func() bool, send func(map[string]any), review func(string)) {
	toggle := func(action, field string) {
		send(map[string]any{"action": action, "id": item.ID, "revision": revision, "field": field})
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		if strings.HasPrefix(item.CoverURL, "https://") || strings.HasPrefix(item.CoverURL, "http://") {
			netimage.Image(item.CoverURL, netimage.Options{MaxSide: 144}).Style(s.Size(44), s.Radius(8))
		} else {
			id := ""
			if item.HasCurrentCover {
				id = item.ID
			}
			coverTile(id, 44, 8, "♪")
		}
		confidence := map[string]string{"HIGH": "匹配度高", "MEDIUM": "建议核对", "LOW": "请仔细核对"}
		scrapeSongTitle(item.Title, scrapeJoin(item.Artist, item.Album, confidence[item.Confidence]))
		scrapeCheck(len(item.CheckedFields) > 0, "选择此首", func() bool { return busy() || len(item.Fields) == 0 }, func() { toggle("toggleChecked", "") })
		ui.Button(func() string {
			if expanded.Get() == item.ID {
				return "收起变更"
			}
			return "查看变更"
		}).Style(flatControl()).OnClick(func() {
			if expanded.Peek() == item.ID {
				expanded.Set("")
			} else {
				expanded.Set(item.ID)
			}
		})
	})
	if len(item.Fields) == 0 {
		chartMessage("信息一致，无需更新")
	} else {
		chartMessage(fmt.Sprintf("%d 项可更新 · 已选 %d 项", len(item.Fields), len(item.CheckedFields)))
	}
	if len(item.FailedRequests) > 0 {
		var labels []string
		for _, request := range item.FailedRequests {
			if request == "cover" {
				labels = append(labels, "封面")
			} else {
				labels = append(labels, "歌曲信息")
			}
		}
		chartMessage(strings.Join(labels, "、") + "请求失败，可进入核对候选重新搜索")
	}
	ui.DynamicOn(func() bool { return expanded.Get() == item.ID }, func(open bool) {
		if !open {
			return
		}
		before := []string{item.CurrentTitle, item.Artist, item.Album, "无", "无"}
		if item.HasCurrentCover {
			before[3] = "已有封面"
		}
		if item.HasCurrentLyrics {
			before[4] = "已有歌词"
		}
		after := []string{item.ResolvedTitle, item.ResolvedArtist, item.ResolvedAlbum, "使用匹配封面", "使用匹配歌词"}
		for index, field := range scrapeFields {
			available := slices.Contains(item.Fields, field.key)
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				scrapeCheck(slices.Contains(item.CheckedFields, field.key), field.label, func() bool { return busy() || !available }, func() { toggle("toggleField", field.key) })
				text := before[index]
				if text == "" {
					text = "无"
				}
				if available {
					text += " → " + after[index]
				}
				ui.Text(text).Style(s.Width(0), s.Grow(1), s.FontSize(13))
			})
		}
		scrapeActions(func() {
			label := "选择此首"
			if len(item.CheckedFields) > 0 {
				label = "取消此首"
			}
			ui.Button(label).Style(flatControl()).Disabled(busy).OnClick(func() { toggle("toggleChecked", "") })
			ui.Button("核对候选").Style(flatControl()).Disabled(busy).OnClick(func() { review(item.ID) })
		})
	})
}

func scrapeCheck(checked bool, label string, disabled func() bool, change func()) {
	value := ui.NewSignal(checked)
	ui.Checkbox(value, label).Disabled(disabled).OnChange(func() { value.Set(checked); change() })
}

func scrapeRetryRows(items []scrapeMissingSong, busy func() bool, act func(string, string), review func(string)) {
	for _, item := range items {
		scrapeActions(func() {
			ui.Text(item.Title).Style(s.Width(0), s.Grow(1), s.SingleLine(true))
			ui.Button("修改搜索词").Style(flatControl()).Disabled(busy).OnClick(func() { review(item.ID) })
			ui.Button("重新匹配").Style(flatControl()).Disabled(busy).OnClick(func() { act("retry", item.ID) })
		})
	}
}

func scrapeSelectionSheet(data *scrapeSnapshot, busy func() bool, send func(map[string]any), close func()) {
	scrapeSummary("批量选择变更", "只选择有新候选的字段；未勾选的内容保持原样。")
	scrapeActions(func() {
		for _, option := range []struct {
			label, action string
			checked       bool
		}{
			{"全部变更", "setAllChecked", true}, {"仅选封面", "selectFields", false}, {"全部取消", "setAllChecked", false},
		} {
			ui.Button(option.label).Style(flatControl(), s.Width(0), s.Grow(1)).Disabled(busy).OnClick(func() {
				send(map[string]any{"action": option.action, "revision": data.Revision, "checked": option.checked, "selected": []string{"cover"}})
			})
		}
	})
	for _, field := range scrapeFields {
		available, selected := 0, 0
		for _, item := range data.Candidates {
			if slices.Contains(item.Fields, field.key) {
				available++
			}
			if slices.Contains(item.CheckedFields, field.key) {
				selected++
			}
		}
		all := available > 0 && selected == available
		scrapeCheck(all, fmt.Sprintf("%s（%d 首可更新）", field.label, available), func() bool { return busy() || available == 0 }, func() {
			send(map[string]any{"action": "setAllFields", "revision": data.Revision, "field": field.key, "checked": !all})
		})
	}
	ui.Button("完成选择").OnClick(close)
}

func scrapeWritebackResult(data *scrapeSnapshot, scroll *ui.ScrollState, busy func() bool, act func(string, string)) {
	scrapeScroll(scroll, func() {
		scrapeSummary("本次更新完成", data.Summary)
		for _, result := range data.Results {
			status := "更新失败"
			switch result.Status {
			case "success":
				status = "已更新"
			case "file-failed":
				status = "文件未更新"
				if result.FileCode == "pending_upload" {
					status = "本地已保存，待上传"
				}
			}
			scrapeActions(func() {
				scrapeSongTitle(result.Title, status)
				if result.Status != "success" && !data.Undoing {
					ui.Button("核对重试").Style(flatControl()).Disabled(busy).OnClick(func() { act("reviewWritebackFailure", result.ID) })
				}
			})
			chartMessage(result.Detail)
		}
		chartMessage("恢复会重新写入音频标签，保存成功后同步更新曲库；WebDAV 文件需要重新上传。")
	})
	scrapeActions(func() {
		undo, next := "恢复标签", "返回队列"
		if data.Undoing {
			undo = "正在恢复…"
		}
		if data.Remaining > 0 {
			next = fmt.Sprintf("继续处理（%d 首）", data.Remaining)
		}
		ui.Button(undo).Style(flatControl(), s.Width(0), s.Grow(1)).Disabled(func() bool { return busy() || data.JournalID == "" }).OnClick(func() { act("undo", data.JournalID) })
		ui.Button(next).Style(s.Width(0), s.Grow(2)).Disabled(busy).OnClick(func() { act("queue", "") })
	})
}

func decodeScrapeCover(data []byte) (*ui.Bitmap, error) {
	size, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || size.Width <= 0 || size.Height <= 0 || size.Width > 16_000_000/size.Height {
		return nil, fmt.Errorf("候选封面格式不受支持或尺寸过大")
	}
	return ui.DecodeBitmapScaled(data, 512)
}

func readScrapeTracks(ctx context.Context, ids []string) ([]song, error) {
	found, err := librarySongsByID(ctx, ids, true)
	if err != nil {
		return nil, err
	}
	tracks := make([]song, 0, len(ids))
	for _, id := range ids {
		track, ok := found[id]
		if !ok {
			track = song{ID: id, Title: "待刮削歌曲"}
		}
		tracks = append(tracks, track)
	}
	return tracks, nil
}
