package main

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"
)

const singleReviewPath = "/library/scrape-review"

type singleReviewState struct {
	MatchInput                                                       *matchInput
	Stage, Error, EmptyReason, Message, NextID, WrittenID, SongTitle string
	Title, Artist, Album                                             string
	ResolvedTitle, ResolvedArtist, ResolvedAlbum                     string
	TitleQuery, ArtistQuery, AlbumQuery                              string
	Revision                                                         int64
	SelectedText, SelectedCover, SelectedLyrics, DefaultText         int
	HasCurrentCover, WholeTextSelected, RequiresReview               bool
	RestoredDraft, DraftBaselineChanged, DraftWriteFailed            bool
	Text                                                             []singleReviewText
	TextGroups                                                       []recordingGroup
	FieldSources                                                     []struct {
		Index  int
		Source string
	}
	Covers                                                           []struct{ URL, Source string }
	Lyrics                                                           []struct{ Source, Kind, Snippet string }
	Checked, Available, Reasons, Warnings                            []string
	AI                                                               singleReviewAI
	Diagnostics                                                      singleReviewDiagnostics
	MetadataSource, MetadataLabel, LyricsSource, LyricsLabel, LrcAPI string
	CandidateSources                                                 string
	SourcesChanged, RetryingSources                                  bool
	MetadataOptions, LyricsOptions                                   []reviewSourceOption
	FailedSourceCount                                                int
	SourceFailures                                                   []string
}

type singleReviewText struct {
	RecordingID, ReleaseID                                   string
	DurationSec                                              float64
	Title, Artist, Album, VersionInfo, DurationLabel, Source string
	Warnings                                                 []string
}

type reviewSourceOption struct{ Key, Label string }

type singleReviewAI struct {
	Running, Ready                  bool
	Error, TextReason, LyricsReason string
	TextIndex, LyricsIndex          *int
}

type singleReviewDiagnostics struct {
	Running               bool
	Error, Query, Sources string
	Completed             int
	Rows                  []diagnosticRow
}

type singleReviewDialog struct {
	kind, label, value string
	index              int
}

type singleReviewUI struct {
	keywords                    [3]*ui.Signal[string]
	search, failures, aiDetails *ui.Signal[bool]
	group                       *ui.Signal[int]
	dialog                      *ui.Signal[*singleReviewDialog]
}

func (page singleReviewUI) query() map[string]any {
	return map[string]any{"title": page.keywords[0].Peek(), "artist": page.keywords[1].Peek(), "album": page.keywords[2].Peek()}
}

// 隐藏时只暂停读取进度。已提交的编辑、关闭诊断和匹配结果仍需送达。
func (page singleReviewUI) nextAction(data *singleReviewState, save, matching, matched, hidden bool) string {
	dialog := page.dialog.Get()
	switch {
	case data.Diagnostics.Running && (dialog == nil || dialog.kind != "diagnostics"):
		return "stopDiagnostics"
	case save && (data.Stage == "review" || data.Stage == "empty"):
		return "saveKeywords"
	case data.AI.Running && matched:
		return "finishAi"
	case data.AI.Running && !matching:
		return "cancelAi"
	case !hidden && (data.Stage == "searching" || data.Stage == "writing" || data.AI.Running || data.Diagnostics.Running || data.RetryingSources):
		return "poll"
	}
	return ""
}

func watchReviewAction(next func() string, run func(string)) {
	view := ui.Current()
	ui.Watch(next, func(action, _ string) {
		if action == "" || action == "poll" {
			return
		}
		ui.OnCleanup(view.After(time.Second, func() {
			if action == next() {
				run(action)
			}
		}))
	})
}

func (v *screen) singleScrapeReview(container ui.Element, router *ui.Router, scroll *ui.ScrollState) {
	ui.DynamicOn(func() string {
		if router.Path() == "/scrape-review" {
			return router.Location()
		}
		return ""
	}, func(location string) {
		selection := reviewFromLocation(location)
		if selection == nil {
			return
		}
		id := selection.ID
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		view := ui.Current()
		state := ui.NewSignal[*singleReviewState](nil)
		busy := ui.NewSignal(false)
		status := ui.NewSignal("")
		dirtyKeywords := ui.NewSignal(false)
		notified := false
		closing := false
		page := singleReviewUI{
			keywords: [3]*ui.Signal[string]{ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal("")},
			search:   ui.NewSignal(false), failures: ui.NewSignal(false), aiDetails: ui.NewSignal(false),
			group: ui.NewSignal(-1), dialog: ui.NewSignal[*singleReviewDialog](nil),
		}
		var stopMatch context.CancelFunc
		var pendingMatch map[string]any
		clearMatch := func() {
			if stopMatch != nil {
				stopMatch()
				stopMatch = nil
			}
			pendingMatch = nil
		}
		ui.OnCleanup(clearMatch)
		var send func(string, map[string]any)
		apply := func(action string, data singleReviewState) {
			if !data.AI.Running {
				clearMatch()
			} else if input := data.MatchInput; input != nil {
				data.MatchInput = nil
				clearMatch()
				matchCtx, stop := context.WithCancel(ctx)
				stopMatch = stop
				go func() {
					result := input.result(matchCtx)
					view.Post(func() {
						if matchCtx.Err() != nil {
							return
						}
						pendingMatch = result
						if !closing && !busy.Peek() {
							send("finishAi", result)
						}
					})
				}()
			}
			previous := state.Peek()
			if !dirtyKeywords.Peek() && (previous == nil || previous.Stage == "searching") {
				page.keywords[0].Set(data.TitleQuery)
				page.keywords[1].Set(data.ArtistQuery)
				page.keywords[2].Set(data.AlbumQuery)
			}
			if previous != nil && previous.SelectedText != data.SelectedText {
				page.group.Set(-1)
			}
			state.Set(&data)
			if action == "lrcApi" {
				view.Toast("LrcApi 地址已保存，重新搜索后生效")
			}
			if data.Stage == "success" && !notified {
				notified = true
				select {
				case v.reload <- struct{}{}:
				default:
				}
			}
		}
		send = func(action string, extras map[string]any) {
			if busy.Peek() || ctx.Err() != nil {
				return
			}
			busy.Set(true)
			if action != "" {
				status.Set("")
			}
			body := map[string]any{"id": id, "action": action}
			if data := state.Peek(); data != nil {
				body["revision"] = data.Revision
			}
			for key, value := range extras {
				body[key] = value
			}
			withKeywords := action == "search" || action == "saveKeywords" || action == "diagnose"
			saving := withKeywords && dirtyKeywords.Peek()
			if withKeywords {
				for key, value := range page.query() {
					body[key] = value
				}
				dirtyKeywords.Set(false)
			}
			go func() {
				request, stop := context.WithTimeout(ctx, 12*time.Second)
				defer stop()
				var data singleReviewState
				err := call(request, singleReviewPath, body, &data)
				view.Post(func() {
					if ctx.Err() != nil {
						return
					}
					if err != nil {
						busy.Set(false)
						if saving {
							dirtyKeywords.Set(true)
						}
						status.Set(err.Error())
						if action != "" && action != "open" && action != "saveKeywords" {
							send("", nil)
						}
						return
					}
					apply(action, data)
					busy.Set(false)
				})
			}()
		}
		open := func() { send("open", map[string]any{"queue": append([]string{}, selection.Queue...)}) }
		view.Post(open)
		hidden := view.WindowHidden()
		next := ui.NewMemo(func() string {
			data := state.Get()
			if data == nil || busy.Get() || closing {
				return ""
			}
			return page.nextAction(data, dirtyKeywords.Get() && status.Get() == "", stopMatch != nil, pendingMatch != nil, hidden.Get())
		})
		watchVisibleProgressFor(ctx, time.Second, 12*time.Second, func() bool { return next.Get() == "poll" },
			func() int64 { return state.Peek().Revision }, func(request context.Context, revision int64) (singleReviewState, error) {
				var data singleReviewState
				err := call(request, singleReviewPath, map[string]any{"id": id, "action": "", "revision": revision}, &data)
				return data, err
			}, func(data singleReviewState, err error) {
				if err != nil {
					status.Set(err.Error())
					return
				}
				apply("", data)
			})
		watchReviewAction(next.Get, func(action string) {
			if action == "finishAi" {
				send(action, pendingMatch)
			} else {
				send(action, nil)
			}
		})
		blocked := func() bool {
			data := state.Get()
			return busy.Get() || data != nil && data.Stage == "writing"
		}
		navigate := func(next bool) {
			if blocked() || ctx.Err() != nil {
				return
			}
			closing = true
			busy.Set(true)
			status.Set("")
			body := map[string]any{"id": id, "action": "leave"}
			if dirtyKeywords.Peek() {
				for key, value := range page.query() {
					body[key] = value
				}
			}
			batch := map[string]any{"action": "cancelReviewQueue"}
			if next {
				batch = map[string]any{"action": "advanceReview", "id": state.Peek().WrittenID}
			}
			go func() {
				request, stop := context.WithTimeout(ctx, 12*time.Second)
				defer stop()
				var data scrapeSnapshot
				err := call(request, scrapePath, batch, &data)
				if err == nil && !next {
					var reply struct{}
					err = call(request, singleReviewPath, body, &reply)
				}
				view.Post(func() {
					if ctx.Err() != nil {
						return
					}
					closing = false
					busy.Set(false)
					if err != nil {
						status.Set(err.Error())
						return
					}
					if next && data.ReviewFirstID != "" {
						router.Replace((scrapeReviewSelection{ID: data.ReviewFirstID, Queue: data.ReviewQueue}).location())
					} else {
						router.Back()
					}
				})
			}()
		}
		dockSwipeBack(container, router, "/scrape-review", func() {
			if !blocked() {
				navigate(false)
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Height(52), s.Shrink(0), s.Padding(0, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
			mediaButton(func() string { return "返回" }, func() *ui.SVG { return backIcon }, 40, 22, blocked, func() { navigate(false) })
			ui.Text("刮削审核").Style(s.FontSize(20), s.FontWeight(s.Semibold))
		})
		ui.Shortcut(0, ui.KeyBack, func() { navigate(false) })
		ui.Shortcut(ui.Alt, ui.KeyLeft, func() { navigate(false) })
		ui.Dynamic(func() { scrapeNotice(status.Get(), func() { status.Set("") }) })
		ui.Column().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Padding(0, 16, 16, 16), s.Gap(8)).Children(func() {
			var stage = func() string {
				if data := state.Get(); data != nil {
					return data.Stage
				}
				return ""
			}
			ui.DynamicOn(stage, func(stage string) {
				switch stage {
				case "":
					ui.Button("读取候选").Style(flatControl()).Disabled(busy.Get).OnClick(open)
				case "searching", "writing", "success":
					scrapeProgress(func() {
						ui.Dynamic(func() {
							data := state.Get()
							if stage != data.Stage {
								return
							}
							if stage == "success" {
								scrapeSummary(data.Message, "")
								if data.DraftWriteFailed {
									chartMessage("歌曲已写回，审核草稿暂未清理。")
									ui.Button("重试清理草稿").Style(flatControl()).Disabled(busy.Get).OnClick(func() { send("clearSavedDraft", nil) })
								}
								if data.NextID != "" {
									ui.Button("核对下一首").Disabled(blocked).OnClick(func() { navigate(true) })
								}
								ui.Button("返回").Style(flatControl()).Disabled(blocked).OnClick(func() { navigate(false) })
								return
							}
							ui.Spinner().Style(s.Size(28))
							if stage == "writing" {
								scrapeSummary("正在写回…", "写入文件与数据库，WebDAV 曲目需数秒")
							} else {
								scrapeSummary("正在搜索候选…", data.SongTitle)
							}
						})
					})
				case "empty", "review":
					singleReviewEditor(id, state, page, stage, scroll, blocked, send, func() { dirtyKeywords.Set(true) })
				}
			})
		})
		singleReviewSheets(id, state, page, busy.Get, send)
	})
}

// 编辑器不展示诊断进度和提交版本号，输入框也有独立的信号。
// 这些字段单独变化时，保留已挂载的候选、封面及滚动位置。
func sameReviewEditor(a, b *singleReviewState) bool {
	x, y := *a, *b
	x.Diagnostics, y.Diagnostics = singleReviewDiagnostics{}, singleReviewDiagnostics{}
	x.Revision, x.TitleQuery, x.ArtistQuery, x.AlbumQuery = y.Revision, y.TitleQuery, y.ArtistQuery, y.AlbumQuery
	return reflect.DeepEqual(x, y)
}

func singleReviewEditor(id string, source *ui.Signal[*singleReviewState], page singleReviewUI, stage string, scroll *ui.ScrollState, busy func() bool, send func(string, map[string]any), keywordChanged func()) {
	state := ui.NewMemoFunc(source.Get, sameReviewEditor)
	scrapeScroll(scroll, func() {
		ui.Dynamic(func() {
			data := state.Get()
			if data.Stage != stage {
				return
			}
			chartMessage(data.Error)
			if data.DraftWriteFailed {
				chartMessage("审核草稿未能保存到设备，请重试最近一次修改。")
			}
			if stage == "empty" {
				if data.EmptyReason != "" {
					scrapeSummary(data.EmptyReason, "可修改下方搜索词后重新搜索")
				}
				return
			}
			scrapeActions(func() {
				coverID := ""
				if data.HasCurrentCover {
					coverID = id
				}
				coverTile(coverID, 48, 8, "♪")
				scrapeSongTitle(data.Title, scrapeJoin(data.Artist, data.Album))
			})
			if data.DraftBaselineChanged {
				chartMessage("歌曲或文件已变化，或无法核对审核基准；本地文件请重新搜索并审核，其他来源请重新核对勾选")
			} else if data.RestoredDraft {
				chartMessage("已恢复上次审核草稿，请核对后手动应用")
			}
			singleReviewSourceFailures(data, page.failures, busy, send)
			singleReviewAIControls(data, page.aiDetails, busy, send)
			scrapeActions(func() {
				ui.Text("搜索词").Style(s.Width(0), s.Grow(1))
				ui.Button(func() string {
					if page.search.Get() {
						return "收起搜索词"
					}
					return "修改搜索词"
				}).Style(flatControl()).OnClick(func() { page.search.Set(!page.search.Peek()) })
			})
			chartMessage("本次来源：" + data.CandidateSources)
			if data.SourcesChanged {
				chartMessage("来源选择已修改，重新搜索后生效")
			}
		})
		ui.DynamicOn(func() bool { return stage == "empty" || page.search.Get() }, func(visible bool) {
			if !visible {
				return
			}
			singleReviewSearch(state, page, busy, send, keywordChanged)
		})
		if stage == "review" {
			ui.Dynamic(func() {
				data := state.Get()
				if data.Stage != "review" {
					return
				}
				singleReviewTextFields(data, busy, send, page.dialog.Set)
				singleReviewCandidates(data, page.group, busy, send)
				singleReviewMedia(id, data, busy, send, page.dialog.Set)
			})
		}
	})
	if stage == "empty" {
		ui.Button("重试").Style(s.Width(s.Fill)).Disabled(func() bool { return busy() || strings.TrimSpace(page.keywords[0].Get()) == "" }).OnClick(func() { send("search", nil) })
		return
	}
	ui.Dynamic(func() {
		data := state.Get()
		if data.Stage != "review" {
			return
		}
		label := "应用"
		if count := len(data.Checked); count > 0 {
			label = fmt.Sprintf("应用（%d）", count)
		}
		ui.Button(label).Style(s.Width(s.Fill), s.Shrink(0)).Disabled(func() bool {
			return busy() || data.AI.Running || data.RetryingSources || len(data.Checked) == 0
		}).OnClick(func() { send("apply", nil) })
	})
}

func singleReviewSearch(state ui.Reader[*singleReviewState], page singleReviewUI, busy func() bool, send func(string, map[string]any), changed func()) {
	for index, input := range page.keywords {
		label := scrapeFields[index].label
		ui.TextInput(input).Placeholder(label).OnChange(changed).Label(label).Style(s.Width(s.Fill))
	}
	ui.Dynamic(func() {
		data := state.Get()
		for _, item := range []singleReviewDialog{
			{kind: "metadataSource", label: "歌曲信息与封面来源", value: data.MetadataLabel},
			{kind: "lyricsSource", label: "歌词来源", value: data.LyricsLabel},
			{kind: "diagnostics", label: "来源诊断", value: "按当前搜索词检查各来源的结果和耗时"},
			{kind: "lrcApi", label: "LrcApi 服务地址", value: data.LrcAPI},
		} {
			ui.Button(scrapeJoin(item.label, item.value)).Style(flatControl(), s.Width(s.Fill), s.SingleLine(true)).Disabled(busy).
				OnClick(func() { page.dialog.Set(&item) })
		}
	})
	chartMessage("歌词同时查询 AMLL 歌词库；修改来源后点击重新搜索生效")
	ui.Button("重新搜索").Style(flatControl()).Disabled(func() bool { return busy() || strings.TrimSpace(page.keywords[0].Get()) == "" }).
		OnClick(func() { send("search", nil) })
}

func singleReviewSourceFailures(data *singleReviewState, expanded *ui.Signal[bool], busy func() bool, send func(string, map[string]any)) {
	if data.FailedSourceCount == 0 {
		return
	}
	scrapeActions(func() {
		ui.Textf("%d 个来源失败，已有候选可用", data.FailedSourceCount).Style(s.Width(0), s.Grow(1), s.FontSize(13))
		if data.RetryingSources {
			ui.Spinner().Style(s.Size(20))
		} else {
			ui.Button("重试").Style(flatControl()).Disabled(busy).OnClick(func() { send("retrySources", nil) })
		}
		singleReviewExpand(expanded, "查看失败原因", "收起失败原因")
	})
	ui.DynamicOn(expanded.Get, func(open bool) {
		if open {
			chartMessage(strings.Join(data.SourceFailures, "\n"))
		}
	})
}

func singleReviewExpand(expanded *ui.Signal[bool], show, hide string) {
	ui.Button(func() string {
		if expanded.Get() {
			return hide
		}
		return show
	}).Style(flatControl()).
		OnClick(func() { expanded.Set(!expanded.Peek()) })
}

func singleReviewAIControls(data *singleReviewState, details *ui.Signal[bool], busy func() bool, send func(string, map[string]any)) {
	scrapeActions(func() {
		ui.Text("AI 帮我选").Style(s.Width(0), s.Grow(1))
		if data.AI.Running {
			ui.Spinner().Style(s.Size(18))
			ui.Button("取消").Style(flatControl()).Disabled(busy).OnClick(func() { send("cancelAi", nil) })
			return
		}
		label := "开始匹配"
		if data.AI.Ready || data.AI.Error != "" {
			label = "重新匹配"
		}
		ui.Button(label).Style(flatControl()).Disabled(func() bool {
			return busy() || data.RetryingSources || len(data.Text) == 0 && len(data.Lyrics) == 0
		}).OnClick(func() { send("matchAi", nil) })
	})
	switch {
	case data.AI.Running:
		chartMessage("正在比较候选…")
	case data.AI.Error != "":
		chartMessage(data.AI.Error)
	case data.AI.Ready:
		scrapeActions(func() {
			ui.Text("已选择候选，请核对后应用").Style(s.Width(0), s.Grow(1), s.FontSize(13))
			singleReviewExpand(details, "查看匹配依据", "收起匹配依据")
		})
		ui.DynamicOn(details.Get, func(open bool) {
			if open {
				chartMessage("歌曲信息：" + data.AI.TextReason)
				chartMessage("歌词：" + data.AI.LyricsReason)
			}
		})
	default:
		chartMessage("比较歌曲信息与歌词候选")
	}
}

func singleReviewDiagnosticsContent(state ui.Reader[*singleReviewState], page singleReviewUI, busy func() bool, send func(string, map[string]any)) {
	running := ui.NewMemo(func() bool { return state.Get().Diagnostics.Running })
	count := ui.NewMemo(func() int { return len(state.Get().Diagnostics.Rows) })
	chartMessage("按当前搜索词和来源逐项查询，不改审核结果、曲库或音频文件。未找到候选不代表来源故障。")
	ui.Text(func() string {
		return "当前：" + page.keywords[0].Get() + " · " + page.keywords[1].Get() + " · " + page.keywords[2].Get()
	}).Style(s.Width(s.Fill), s.FontSize(13))
	ui.DynamicOn(func() string {
		data := state.Get()
		return data.MetadataLabel + " / " + data.LyricsLabel + "；歌词包含 AMLL"
	}, chartMessage)
	chartMessage("AMLL 可复用已加载的索引；命中时重新请求歌词原文。封面仅检查响应头与图片签名。")
	ui.Show(func() bool { return state.Get().Diagnostics.Query != "" }, func() {
		ui.DynamicOn(func() string { return "本次：" + state.Get().Diagnostics.Query }, chartMessage)
		ui.DynamicOn(func() string { return state.Get().Diagnostics.Sources }, chartMessage)
		ui.Text(func() string {
			label := "已停止或完成"
			if running.Get() {
				label = "诊断中"
			}
			return fmt.Sprintf("%s %d/%d", label, state.Get().Diagnostics.Completed, count.Get())
		}).Style(s.Padding(0, 16), s.TextColor(s.Palette.TextMuted))
	})
	ui.DynamicOn(func() string { return state.Get().Diagnostics.Error }, func(message string) {
		if message != "" {
			ui.Text(message).Style(s.Width(s.Fill), s.FontSize(13))
		}
	})
	ui.Button(func() string {
		if running.Get() {
			return "停止诊断"
		}
		return "开始诊断"
	}).Style(flatControl()).Disabled(func() bool {
		return busy() || !running.Get() && strings.TrimSpace(page.keywords[0].Get()) == ""
	}).OnClick(func() {
		if running.Peek() {
			send("stopDiagnostics", nil)
		} else {
			send("diagnose", nil)
		}
	})
	ui.Show(func() bool { return count.Get() > 0 }, func() {
		// 诊断目标按固定顺序占位，多个来源可能共用同一个显示名。
		indices := func() []int {
			items := make([]int, count.Get())
			for i := range items {
				items[i] = i
			}
			return items
		}
		ui.List(indices, func(i int) int { return i }, func(i int, _ ui.ListRow) {
			row := ui.NewMemo(func() diagnosticRow {
				rows := state.Get().Diagnostics.Rows
				if i >= len(rows) {
					return diagnosticRow{}
				}
				return rows[i]
			})
			ui.Column().Style(s.Width(s.Fill), s.Padding(6), s.Gap(2)).Children(func() {
				ui.Text(func() string {
					item := row.Get()
					return item.Source + " · " + item.dimensionLabel()
				}).Style(s.FontSize(14), s.FontWeight(s.Semibold))
				ui.Text(func() string { return row.Get().summary(running.Get()) }).
					Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			})
		}).EstimatedRowHeight(54).Style(s.Width(s.Fill), s.Shrink(0), s.Height(func() float32 {
			return float32(min(300, count.Get()*54))
		}))
	})
}

func singleReviewTextFields(data *singleReviewState, busy func() bool, send func(string, map[string]any), open func(*singleReviewDialog)) {
	scrapeActions(func() {
		ui.Text("歌曲信息").Style(s.Width(0), s.Grow(1))
		ui.Button("全选").Style(flatControl()).Disabled(busy).OnClick(func() { send("setChecked", map[string]any{"checked": true}) })
		ui.Button("全不选").Style(flatControl()).Disabled(busy).OnClick(func() { send("setChecked", map[string]any{"checked": false}) })
	})
	if len(data.Reasons) > 0 {
		chartMessage("匹配依据：" + strings.Join(data.Reasons, " · "))
	}
	if len(data.Warnings) > 0 {
		chartMessage("请核对：" + strings.Join(data.Warnings, "；"))
	}
	if data.RequiresReview {
		chartMessage("请核对后手动勾选要应用的歌曲信息")
	}
	current := []string{data.Title, data.Artist, data.Album}
	resolved := []string{data.ResolvedTitle, data.ResolvedArtist, data.ResolvedAlbum}
	for index, field := range scrapeFields[:3] {
		original, candidate := current[index], resolved[index]
		available := slices.Contains(data.Available, field.key)
		changed := available && candidate != original
		status := "有变化"
		switch {
		case !available:
			status = "无候选，保持当前值"
		case !changed:
			status = "与当前相同"
		case strings.TrimSpace(original) == "":
			status = "可补全"
		}
		if strings.TrimSpace(original) == "" {
			original = "未填写"
		}
		ui.Column().Style(s.Width(s.Fill), s.Padding(8), s.Gap(3), s.Radius(8), s.Background(s.Palette.Surface)).Children(func() {
			scrapeActions(func() {
				scrapeCheck(slices.Contains(data.Checked, field.key), field.label+" · "+status, func() bool { return busy() || !available }, func() {
					send("toggle", map[string]any{"field": field.key})
				})
			})
			chartMessage("当前：" + original)
			if changed {
				ui.Text("候选：" + candidate).Style(s.Width(s.Fill))
			}
			if index < len(data.FieldSources) && data.FieldSources[index].Source != "" {
				chartMessage("来源：" + data.FieldSources[index].Source)
			}
			if slices.ContainsFunc(data.Text, func(hit singleReviewText) bool { return strings.TrimSpace(hit.field(index)) != "" }) {
				label := "选择" + field.label + "来源"
				ui.Button(label).Style(flatControl()).Disabled(busy).OnClick(func() { open(&singleReviewDialog{kind: "textField", label: label, index: index}) })
			}
		})
	}
	ui.Button("编辑").Style(flatControl()).Disabled(busy).OnClick(func() {
		if data.AI.Running || data.AI.Ready {
			send("cancelAi", nil)
		}
		open(&singleReviewDialog{kind: "edit", label: "编辑歌曲信息"})
	})
}

func (hit singleReviewText) field(index int) string {
	return [3]string{hit.Title, hit.Artist, hit.Album}[index]
}

func (hit singleReviewText) details() string {
	var lines []string
	if hit.VersionInfo != "" {
		lines = append(lines, "版本："+hit.VersionInfo)
	}
	if hit.DurationLabel != "" {
		lines = append(lines, hit.DurationLabel)
	}
	lines = append(lines, hit.Warnings...)
	return strings.Join(lines, "\n")
}

func singleReviewCandidates(data *singleReviewState, group *ui.Signal[int], busy func() bool, send func(string, map[string]any)) {
	if len(data.TextGroups) == 0 {
		return
	}
	chartMessage(fmt.Sprintf("歌曲候选 %d · 点击替换标题、歌手和专辑", len(data.Text)))
	ui.Dynamic(func() {
		anchor := group.Get()
		if anchor < 0 {
			anchor = data.SelectedText
		}
		active := slices.IndexFunc(data.TextGroups, func(recording recordingGroup) bool {
			return slices.Contains(recording.Indices, anchor)
		})
		if active < 0 {
			active = 0
		}
		if len(data.TextGroups) > 1 {
			ui.Row().Scrollbars(false).Style(s.Width(s.Fill), s.Height(42), s.Overflow(s.ScrollX), s.Gap(8)).Children(func() {
				for index, recording := range data.TextGroups {
					first := recording.Indices[0]
					hit := data.Text[first]
					label := scrapeJoin(hit.Title, hit.Artist, hit.VersionInfo)
					if label == "" {
						label = "（无标题）"
					}
					if index == active {
						label += " · 已展开"
					}
					ui.Button(label).Style(flatControl(), s.Shrink(0)).OnClick(func() { group.Set(first) })
				}
			})
		}
		for _, release := range data.TextGroups[active].Releases {
			album := "专辑未提供"
			for _, index := range release.Indices {
				if value := data.Text[index].Album; value != "" {
					album = value
					break
				}
			}
			chartMessage(album)
			ui.Row().Scrollbars(false).Style(s.Width(s.Fill), s.Overflow(s.ScrollX), s.Align(s.Start), s.Gap(8)).Children(func() {
				for _, index := range release.Indices {
					hit := data.Text[index]
					label := hit.Source
					if data.AI.TextIndex != nil && *data.AI.TextIndex == index {
						label += " · AI 推荐"
					} else if data.AI.TextIndex == nil && index == data.DefaultText {
						label += " · 推荐"
					}
					if data.WholeTextSelected && index == data.SelectedText {
						label += " · 已选"
					}
					title := hit.Title
					if title == "" {
						title = "（无标题）"
					}
					ui.Button("").Label(scrapeJoin(title, label)).Style(flatControl(), s.Direction(s.Vertical), s.Width(210), s.Shrink(0), s.Align(s.Start), s.Gap(3)).
						Disabled(busy).OnClick(func() { send("text", map[string]any{"index": index}) }).Children(func() {
						ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.Accent))
						ui.Text(title).Style(s.Width(s.Fill), s.MaxLines(2))
						chartMessage(scrapeJoin(hit.Artist, hit.Album))
						chartMessage(hit.details())
					})
				}
			})
		}
	})
}

func singleReviewMedia(id string, data *singleReviewState, busy func() bool, send func(string, map[string]any), open func(*singleReviewDialog)) {
	fieldHeader := func(field, label string, count int) {
		scrapeActions(func() {
			scrapeCheck(slices.Contains(data.Checked, field), label, func() bool { return busy() || !slices.Contains(data.Available, field) }, func() {
				send("toggle", map[string]any{"field": field})
			})
			ui.Box().Style(s.Grow(1))
			chartMessage(fmt.Sprintf("候选 %d", count))
		})
	}
	fieldHeader("cover", "封面", len(data.Covers))
	ui.Row().Scrollbars(false).Style(s.Width(s.Fill), s.Height(100), s.Overflow(s.ScrollX), s.Gap(8)).Children(func() {
		ui.Column().Style(s.Width(76), s.Shrink(0), s.Align(s.Center)).Children(func() {
			coverID := ""
			if data.HasCurrentCover {
				coverID = id
			}
			coverTile(coverID, 72, 8, "♪")
			chartMessage("本地")
		})
		for index, cover := range data.Covers {
			ui.Column().Style(s.Width(76), s.Shrink(0), s.Align(s.Center)).Children(func() {
				border := s.Palette.Border
				if index == data.SelectedCover {
					border = s.Palette.Accent
				}
				ui.Button("").Label(fmt.Sprintf("封面候选 %d", index+1)).Style(flatControl(), s.Size(72), s.MinWidth(72), s.Padding(2), s.BorderWidth(2), s.BorderColor(border)).
					Disabled(busy).OnClick(func() {
					if index == data.SelectedCover {
						open(&singleReviewDialog{kind: "coverImage", label: "封面预览", value: cover.URL})
					} else {
						send("cover", map[string]any{"index": index})
					}
				}).Children(func() {
					netimage.Image(cover.URL, netimage.Options{MaxSide: 224}).Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(6))
				})
				ui.Text(cover.Source).Style(s.Width(s.Fill), s.SingleLine(true), s.FontSize(12))
			})
		}
	})
	fieldHeader("lyrics", "歌词", len(data.Lyrics))
	if len(data.Lyrics) == 0 {
		chartMessage("未命中歌词候选")
	}
	for index, lyric := range data.Lyrics {
		label := fmt.Sprintf("%d · %s", index+1, scrapeJoin(lyric.Source, lyric.Kind))
		if data.AI.LyricsIndex != nil && *data.AI.LyricsIndex == index {
			label += " · AI 推荐"
		}
		if data.SelectedLyrics == index {
			label += " · 已选"
		}
		ui.Button("").Label(label).Style(flatControl(), s.Direction(s.Vertical), s.Align(s.Start), s.Width(s.Fill), s.Gap(4)).
			Disabled(busy).OnClick(func() { send("lyrics", map[string]any{"index": index}) }).Children(func() {
			ui.Text(label).Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(s.Palette.Accent))
			ui.Text(lyric.Snippet).Style(s.Width(s.Fill), s.MaxLines(3))
		})
		ui.Button("查看完整歌词").Style(flatControl()).Disabled(busy).OnClick(func() {
			open(&singleReviewDialog{kind: "lyricsText", label: "歌词预览", index: index, value: scrapeJoin(lyric.Source, lyric.Kind)})
		})
	}
}

func singleReviewSheets(id string, state *ui.Signal[*singleReviewState], page singleReviewUI, busy func() bool, send func(string, map[string]any)) {
	toolActionSheet(page.dialog, "刮削审核选项", func(item *singleReviewDialog, close func()) {
		data := state.Peek()
		if data == nil {
			return
		}
		submit := func(action string, body map[string]any) { send(action, body); close() }
		scrapeSummary(item.label, "")
		switch item.kind {
		case "metadataSource", "lyricsSource":
			options, selected := data.MetadataOptions, data.MetadataSource
			if item.kind == "lyricsSource" {
				options, selected = data.LyricsOptions, data.LyricsSource
			}
			for _, option := range options {
				label := option.Label
				if option.Key == selected {
					label += "（已选）"
				}
				ui.Button(label).Style(flatControl(), s.Width(s.Fill)).Disabled(busy).OnClick(func() { submit(item.kind, map[string]any{"value": option.Key}) })
			}
		case "lrcApi":
			chartMessage("默认使用官方公开服务；也可填写无需鉴权的自托管服务地址。留空恢复默认。")
			address := ui.NewSignal(data.LrcAPI)
			ui.TextInput(address).Label("服务地址").Style(s.Width(s.Fill))
			ui.Button("保存地址").Disabled(busy).OnClick(func() { submit("lrcApi", map[string]any{"value": address.Peek()}) })
		case "diagnostics":
			singleReviewDiagnosticsContent(state, page, busy, send)
		case "edit":
			values := [3]*ui.Signal[string]{}
			original := []string{data.Title, data.Artist, data.Album}
			for index, value := range []string{data.ResolvedTitle, data.ResolvedArtist, data.ResolvedAlbum} {
				if value == "" {
					value = original[index]
				}
				values[index] = ui.NewSignal(value)
				label := scrapeFields[index].label + "覆写"
				ui.TextInput(values[index]).Placeholder(label).Label(label).Style(s.Width(s.Fill))
			}
			ui.Button("应用编辑").Disabled(busy).OnClick(func() {
				submit("editFields", map[string]any{"title": values[0].Peek(), "artist": values[1].Peek(), "album": values[2].Peek()})
			})
		case "textField":
			for index, hit := range data.Text {
				value := hit.field(item.index)
				if strings.TrimSpace(value) == "" {
					continue
				}
				if item.index < len(data.FieldSources) && index == data.FieldSources[item.index].Index {
					value += " · 已选"
				}
				ui.Button("").Label(value).Style(flatControl(), s.Direction(s.Vertical), s.Align(s.Start), s.Width(s.Fill), s.Gap(4)).Disabled(busy).
					OnClick(func() { submit("textField", map[string]any{"index": index, "field": scrapeFields[item.index].key}) }).Children(func() {
					ui.Text(value).Style(s.Width(s.Fill))
					chartMessage(scrapeJoin(hit.Source, hit.Title, hit.Artist, hit.Album))
					chartMessage(hit.details())
				})
			}
		case "coverImage":
			netimage.Image(item.value, netimage.Options{Fit: ui.Contain, MaxSide: 1024}).Style(s.Width(s.Fill), s.AspectRatio(1))
		case "lyricsText":
			chartMessage(item.value)
			loadExplorePart(item.index, func(ctx context.Context, index int) (string, error) {
				var reply struct{ Text string }
				err := call(ctx, singleReviewPath, map[string]any{"id": id, "action": "lyricsPreview", "index": index, "revision": data.Revision}, &reply)
				return reply.Text, err
			}, func(text string) { ui.Text(text).Style(s.Width(s.Fill)) })
		}
		ui.Button("关闭").Style(flatControl()).OnClick(func() {
			close()
		})
	})
}

type diagnosticRow struct {
	Source, Dimension, Status, Failure string
	ImageChecked                       bool
	CandidateCount, HTTPStatus         int
	ElapsedMS                          int64
}

func (row diagnosticRow) dimensionLabel() string {
	switch row.Dimension {
	case "TEXT":
		return "歌曲信息"
	case "COVER":
		return "封面"
	case "LYRICS":
		return "歌词"
	}
	return row.Dimension
}

func (row diagnosticRow) summary(running bool) string {
	var message string
	switch row.Status {
	case "OK":
		if row.ImageChecked {
			message = "图片头检查通过"
		} else {
			message = fmt.Sprintf("成功，%d 个候选", row.CandidateCount)
		}
	case "NO_MATCH":
		message = "未找到候选"
	case "UNVERIFIED":
		message = "已取得地址，图片尚未验证"
	case "FAILED":
		message = row.Failure
		if message == "" {
			message = "请求失败，请稍后重试"
		}
		if row.ImageChecked {
			message = "图片检查失败：" + message
		}
		if row.HTTPStatus != 0 {
			message += fmt.Sprintf("（HTTP %d）", row.HTTPStatus)
		}
	default:
		if running {
			return "等待结果"
		}
		return "未执行"
	}
	return fmt.Sprintf("%s · %d 毫秒", message, row.ElapsedMS)
}
