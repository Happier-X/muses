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

const singleReviewPath = "/library/scrape-review"

type singleReviewState struct {
	Stage, Error, Message, NextID                    string
	Title, Artist, Album                             string
	ResolvedTitle, ResolvedArtist, ResolvedAlbum     string
	TitleQuery, ArtistQuery, AlbumQuery              string
	Revision                                         int64
	SelectedText, SelectedCover, SelectedLyrics      int
	HasCurrentCover, CoverApproved                   bool
	RestoredDraft, DraftBaselineChanged              bool
	DraftWriteFailed                                 bool
	Text                                             []struct{ Label, Source string }
	Covers, Lyrics, Checked, Available               []string
	AI                                               singleReviewAI
	Diagnostics                                      singleReviewDiagnostics
	MetadataSource, MetadataLabel                    string
	LyricsSource, LyricsLabel, LrcAPI                string
	CandidateSources                                 string
	SourcesChanged, RetryingSources, CanRetrySources bool
	MetadataOptions, LyricsOptions                   []reviewSourceOption
	SourceFailures                                   []string
}

type reviewSourceOption struct{ Key, Label string }

type singleReviewAI struct {
	Running, Ready, Suggested       bool
	Error, TextReason, LyricsReason string
	TextIndex, LyricsIndex          *int
}

type singleReviewDiagnostics struct {
	Running               bool
	Error, Query, Sources string
	Completed             int
	Rows                  []struct{ Source, Dimension, Summary string }
}

type singleReviewDialog struct {
	kind, field, label, value string
}

func (v *screen) singleScrapeReview(router *ui.Router, selected *ui.Signal[string]) {
	ui.DynamicOn(func() string {
		if router.Path() == "/scrape-review" {
			return selected.Get()
		}
		return ""
	}, func(id string) {
		if id == "" {
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		view := ui.Current()
		state := ui.NewSignal[*singleReviewState](nil)
		busy := ui.NewSignal(false)
		notified := false
		status := ui.NewSignal("")
		dialog := ui.NewSignal[*singleReviewDialog](nil)
		send := func(action string, extras map[string]any) {
			if busy.Get() || ctx.Err() != nil {
				return
			}
			busy.Set(true)
			status.Set("")
			body := map[string]any{"id": id, "action": action}
			if data := state.Peek(); data != nil {
				body["revision"] = data.Revision
			}
			for key, value := range extras {
				body[key] = value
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
					busy.Set(false)
					if err != nil {
						status.Set(err.Error())
						return
					}
					state.Set(&data)
					switch action {
					case "saveKeywords":
						if !data.DraftWriteFailed {
							view.Toast("已保存搜索词")
						}
					case "lrcApi":
						view.Toast("地址已保存，下次查询生效")
					}
					if data.Stage == "success" && !notified {
						notified = true
						select {
						case v.reload <- struct{}{}:
						default:
						}
					}
				})
			}()
		}
		view.Post(func() { send("open", nil) })
		var stopPoll func()
		var poll func()
		poll = func() {
			if data := state.Peek(); data != nil &&
				(data.Stage == "searching" || data.Stage == "writing" || data.AI.Running || data.Diagnostics.Running || data.RetryingSources) {
				send("", nil)
			}
			stopPoll = view.After(2*time.Second, poll)
		}
		stopPoll = view.After(2*time.Second, poll)
		ui.OnCleanup(func() { stopPoll() })
		ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Align(s.Center), s.Padding(0, 16), s.Gap(12)).Children(func() {
			ui.Button("返回").Style(flatControl()).OnClick(router.Back)
			ui.Text("单曲审核").Style(s.FontSize(18), s.FontWeight(s.Semibold))
		})
		ui.Dynamic(func() { chartMessage(status.Get()) })
		ui.Column().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Overflow(s.ScrollY), s.Padding(0, 16, 16, 16), s.Gap(12)).Children(func() {
			ui.Dynamic(func() {
				data := state.Get()
				if data == nil {
					ui.Button("读取候选").Style(flatControl()).Disabled(busy.Get).OnClick(func() { send("open", nil) })
					return
				}
				chartMessage(data.Error)
				if data.DraftWriteFailed && data.Stage != "success" {
					chartMessage("审核草稿未能保存到设备，请重试最近一次修改。")
				}
				switch data.Stage {
				case "searching":
					chartMessage("正在搜索候选…")
				case "writing":
					chartMessage("正在写回歌曲标签…")
				case "success":
					ui.Text(data.Message).Style(s.FontWeight(s.Semibold))
					if data.DraftWriteFailed {
						chartMessage("歌曲已写回，审核草稿暂未清理。")
						ui.Button("重试清理草稿").Style(flatControl()).Disabled(busy.Get).OnClick(func() { send("clearSavedDraft", nil) })
					}
					if data.NextID != "" {
						ui.Button("审核下一首").OnClick(func() { selected.Set(data.NextID) })
					}
					ui.Button("返回刮削").Style(flatControl()).OnClick(router.Back)
				case "empty", "review":
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Button("修改搜索词").Style(flatControl()).Disabled(busy.Get).
							OnClick(func() { dialog.Set(&singleReviewDialog{kind: "search"}) })
						ui.Button("搜索来源").Style(flatControl()).Disabled(busy.Get).
							OnClick(func() { dialog.Set(&singleReviewDialog{kind: "sources"}) })
						ui.Button("来源诊断").Style(flatControl()).Disabled(busy.Get).
							OnClick(func() { dialog.Set(&singleReviewDialog{kind: "diagnostics"}) })
					})
					if data.Stage == "review" {
						switch {
						case data.DraftBaselineChanged:
							chartMessage("歌曲或文件已变化，或无法核对原版本。请重新核对字段；本地文件需要重新搜索后再写回。")
						case data.RestoredDraft:
							chartMessage("已恢复上次审核草稿，请核对后再写回。")
						}
						singleReviewSourceFailures(data, busy.Get, send)
						singleReviewAIControls(data, busy.Get, send, func() { router.Push("/recommendation-settings") })
						singleReviewContent(data, busy.Get, send, dialog.Set)
					}
				}
			})
		})
		ui.DialogFor(dialog, func(item *singleReviewDialog, panel ui.Element) {
			data := state.Peek()
			if data == nil {
				return
			}
			submit := func(action string, body map[string]any) {
				dialog.Set(nil)
				send(action, body)
			}
			panel.Children(func() {
				switch item.kind {
				case "sources":
					panel.Label("搜索来源")
					singleReviewSources(data, dialog.Set)
				case "metadataSource", "lyricsSource":
					title, options, selected := "歌曲信息与封面来源", data.MetadataOptions, data.MetadataSource
					if item.kind == "lyricsSource" {
						title, options, selected = "歌词来源", data.LyricsOptions, data.LyricsSource
					}
					panel.Label(title)
					ui.Text(title).Style(s.FontWeight(s.Semibold))
					ui.List(options, func(option reviewSourceOption) string { return option.Key }, func(option reviewSourceOption, _ ui.ListRow) {
						label := option.Label
						if option.Key == selected {
							label += "（已选）"
						}
						ui.Button(label).Style(flatControl(), s.Width(s.Fill), s.Height(40)).
							Disabled(busy.Get).OnClick(func() { submit(item.kind, map[string]any{"value": option.Key}) })
					}).RowHeight(40).Style(s.Width(s.Fill), s.Height(min(280, len(options)*40)))
				case "lrcApi":
					panel.Label("LrcApi 服务地址")
					address := ui.NewSignal(data.LrcAPI)
					ui.Text("LrcApi 服务地址").Style(s.FontWeight(s.Semibold))
					ui.TextInput(address).Label("服务地址").Placeholder("留空恢复默认").Style(s.Width(s.Fill))
					ui.Button("保存地址").Disabled(busy.Get).OnClick(func() {
						submit("lrcApi", map[string]any{"value": address.Get()})
					})
				case "diagnostics":
					panel.Label("来源诊断")
					ui.Dynamic(func() {
						if latest := state.Get(); latest != nil {
							singleReviewDiagnosticsContent(latest, busy.Get, send)
						}
					})
				case "search":
					title := ui.NewSignal(data.TitleQuery)
					artist := ui.NewSignal(data.ArtistQuery)
					album := ui.NewSignal(data.AlbumQuery)
					ui.Text("修改搜索词").Style(s.FontWeight(s.Semibold))
					ui.TextInput(title).Label("歌名").Placeholder("歌名").Style(s.Width(s.Fill))
					ui.TextInput(artist).Label("艺术家").Placeholder("艺术家").Style(s.Width(s.Fill))
					ui.TextInput(album).Label("专辑").Placeholder("专辑").Style(s.Width(s.Fill))
					query := func() map[string]any {
						return map[string]any{"title": title.Get(), "artist": artist.Get(), "album": album.Get()}
					}
					if data.Stage == "review" {
						ui.Button("保存搜索词").Style(flatControl()).Disabled(busy.Get).OnClick(func() { submit("saveKeywords", query()) })
					}
					ui.Button("重新搜索").Disabled(func() bool { return busy.Get() || title.Get() == "" }).OnClick(func() {
						submit("search", query())
					})
				case "edit":
					value := ui.NewSignal(item.value)
					ui.Text(item.label).Style(s.FontWeight(s.Semibold))
					ui.TextInput(value).Label(item.label).Style(s.Width(s.Fill))
					ui.Button("更新审核值").OnClick(func() { submit("edit", map[string]any{"field": item.field, "value": value.Get()}) })
				case "text", "textField", "cover", "lyrics":
					singleReviewOptions(data, item, submit)
				case "apply":
					ui.Text("将已勾选的字段写入这首歌曲的文件标签和曲库记录。").Style(s.Width(s.Fill))
					ui.Button("确认写回").Disabled(busy.Get).OnClick(func() { submit("apply", nil) })
				case "previewLyrics", "previewCover":
					singleReviewPreview(id, data, item.kind, func(token int64) { submit("approveCover", map[string]any{"token": token}) })
				}
				ui.Button("关闭").Style(flatControl()).Disabled(busy.Get).OnClick(func() {
					if item.kind == "diagnostics" && state.Peek().Diagnostics.Running {
						send("stopDiagnostics", nil)
					}
					dialog.Set(nil)
				})
			})
		})
	})
}

func singleReviewSources(data *singleReviewState, open func(*singleReviewDialog)) {
	ui.Text("搜索来源").Style(s.FontSize(18), s.FontWeight(s.Semibold))
	for _, item := range []struct{ title, value, kind string }{
		{"歌曲信息与封面来源", data.MetadataLabel, "metadataSource"},
		{"歌词来源", data.LyricsLabel, "lyricsSource"},
		{"LrcApi 服务地址", data.LrcAPI, "lrcApi"},
	} {
		ui.Text(item.title).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.Button(item.value).Label(item.title).Style(flatControl(), s.Width(s.Fill), s.SingleLine(true)).
			OnClick(func() { open(&singleReviewDialog{kind: item.kind}) })
	}
	ui.Text("歌词同时查询 AMLL。修改来源后，重新搜索会更新当前候选。").Style(s.Width(s.Fill), s.FontSize(13))
}

func singleReviewSourceFailures(data *singleReviewState, busy func() bool, send func(string, map[string]any)) {
	if data.SourcesChanged {
		ui.Text("当前候选来自 "+data.CandidateSources+"。重新搜索后应用新的来源设置。").
			Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	}
	for _, failure := range data.SourceFailures {
		ui.Text(failure).Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	}
	if data.RetryingSources {
		ui.Text("正在重试失败来源…").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	} else if data.CanRetrySources {
		ui.Button("仅重试失败来源").Style(flatControl()).Disabled(busy).OnClick(func() { send("retrySources", nil) })
	}
}

func singleReviewAIControls(data *singleReviewState, busy func() bool, send func(string, map[string]any), settings func()) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(10), s.Gap(6), s.Radius(12), s.Background(s.Palette.Surface)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text("AI 帮我选").Style(s.Grow(1), s.FontWeight(s.Semibold))
			if data.AI.Running {
				ui.Button("取消").Label("取消 AI 匹配").Style(flatControl()).Disabled(busy).
					OnClick(func() { send("cancelAi", nil) })
			} else {
				label := "开始匹配"
				if data.AI.Ready || data.AI.Error != "" {
					label = "重新匹配"
				}
				ui.Button(label).Label("开始 AI 匹配").Style(flatControl()).
					Disabled(func() bool { return busy() || data.RetryingSources || len(data.Text) == 0 && len(data.Lyrics) == 0 }).
					OnClick(func() { send("matchAi", nil) })
			}
		})
		switch {
		case data.AI.Running:
			ui.Text("正在比较歌曲信息和歌词候选…").Style(s.TextColor(s.Palette.TextMuted))
		case data.AI.Error != "":
			ui.Text(data.AI.Error).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
			ui.Button("推荐设置").Label("打开 AI 服务配置").Style(flatControl()).OnClick(settings)
		case data.AI.Ready:
			message := "AI 未找到足够明确的候选"
			if data.AI.Suggested {
				message = "已更新候选选择，请核对后再写回"
			}
			ui.Text(message).Style(s.FontWeight(s.Semibold))
			for _, detail := range []string{"歌曲信息：" + data.AI.TextReason, "歌词：" + data.AI.LyricsReason} {
				ui.Text(detail).Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			}
		default:
			ui.Text("用已配置的 AI 服务比较歌曲信息和歌词候选。").Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		}
	})
}

func singleReviewDiagnosticsContent(data *singleReviewState, busy func() bool, send func(string, map[string]any)) {
	report := data.Diagnostics
	ui.Text("来源诊断").Style(s.FontSize(18), s.FontWeight(s.Semibold))
	ui.Text("按当前搜索词和来源逐项查询，审核选择和音频标签会保留。").Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	if report.Query != "" {
		ui.Text(report.Query+" · "+report.Sources).Style(s.Width(s.Fill), s.FontSize(13))
		ui.Text(fmt.Sprintf("已检查 %d / %d", report.Completed, len(report.Rows))).Style(s.FontSize(13))
	}
	if report.Error != "" {
		ui.Text(report.Error).Style(s.Width(s.Fill), s.FontSize(13))
	}
	if report.Running {
		ui.Button("停止诊断").Style(flatControl()).Disabled(busy).OnClick(func() { send("stopDiagnostics", nil) })
	} else {
		ui.Button("开始诊断").Style(flatControl()).Disabled(func() bool { return busy() || strings.TrimSpace(data.TitleQuery) == "" }).
			OnClick(func() { send("diagnose", nil) })
	}
	if len(report.Rows) > 0 {
		ui.Column().Style(s.Width(s.Fill), s.Height(min(300, len(report.Rows)*54)), s.Overflow(s.ScrollY), s.Gap(4)).Children(func() {
			for _, row := range report.Rows {
				ui.Column().Style(s.Width(s.Fill), s.Padding(4, 6), s.Gap(2)).Children(func() {
					ui.Text(row.Source+" · "+row.Dimension).Style(s.FontSize(14), s.FontWeight(s.Semibold))
					ui.Text(row.Summary).Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				})
			}
		})
	}
}

func singleReviewContent(data *singleReviewState, busy func() bool, send func(string, map[string]any), dialog func(*singleReviewDialog)) {
	ui.Text(data.Title).Style(s.FontSize(20), s.FontWeight(s.Semibold), s.SingleLine(true))
	if len(data.Text) > 0 {
		ui.Button(fmt.Sprintf("切换文本候选（%d）", len(data.Text))).Style(flatControl()).Disabled(busy).
			OnClick(func() { dialog(&singleReviewDialog{kind: "text", label: "文本候选"}) })
	}
	check := func(key, label string) {
		if slices.Contains(data.Available, key) || slices.Contains(data.Checked, key) {
			if slices.Contains(data.Checked, key) {
				label = "已选 " + label
			} else {
				label = "选中 " + label
			}
			ui.Button(label).Style(flatControl()).Disabled(busy).OnClick(func() { send("toggle", map[string]any{"field": key}) })
		}
	}
	for _, field := range []struct{ key, label, old, value string }{
		{"title", "歌名", data.Title, data.ResolvedTitle},
		{"artist", "艺术家", data.Artist, data.ResolvedArtist},
		{"album", "专辑", data.Album, data.ResolvedAlbum},
	} {
		ui.Column().Style(s.Width(s.Fill), s.Padding(10), s.Gap(4), s.Radius(12), s.Background(s.Palette.Surface)).Children(func() {
			ui.Text(field.label).Style(s.FontWeight(s.Semibold))
			ui.Text("当前  "+field.old).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
			if field.value != "" {
				ui.Text("审核值  " + field.value).Style(s.Width(s.Fill))
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
				check(field.key, field.label)
				ui.Button("编辑").Style(flatControl()).Disabled(busy).
					OnClick(func() {
						dialog(&singleReviewDialog{kind: "edit", field: field.key, label: field.label, value: field.value})
					})
				if len(data.Text) > 0 {
					ui.Button("选择来源").Style(flatControl()).Disabled(busy).
						OnClick(func() {
							dialog(&singleReviewDialog{kind: "textField", field: field.key, label: field.label + "候选"})
						})
				}
			})
		})
	}
	for _, item := range []struct {
		kind, label, preview string
		count, selected      int
	}{
		{"cover", "封面", "previewCover", len(data.Covers), data.SelectedCover},
		{"lyrics", "歌词", "previewLyrics", len(data.Lyrics), data.SelectedLyrics},
	} {
		if item.count == 0 {
			continue
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
			ui.Button(fmt.Sprintf("%s候选（%d）", item.label, item.count)).Style(flatControl()).Disabled(busy).
				OnClick(func() { dialog(&singleReviewDialog{kind: item.kind, label: item.label + "候选"}) })
			if item.selected >= 0 {
				ui.Button("查看").Label("查看候选" + item.label).Style(flatControl()).
					OnClick(func() { dialog(&singleReviewDialog{kind: item.preview}) })
			}
			if item.kind != "cover" || data.CoverApproved || slices.Contains(data.Checked, "cover") {
				check(item.kind, item.label)
			}
		})
	}
	ui.Button("应用所选字段").Disabled(func() bool {
		return busy() || data.AI.Running || data.RetryingSources || len(data.Checked) == 0 || slices.Contains(data.Checked, "cover") && !data.CoverApproved
	}).OnClick(func() { dialog(&singleReviewDialog{kind: "apply"}) })
	if slices.Contains(data.Checked, "cover") && !data.CoverApproved {
		chartMessage("写入封面前，请重新查看并确认候选图片。")
	}
}

func singleReviewOptions(data *singleReviewState, item *singleReviewDialog, submit func(string, map[string]any)) {
	var labels []string
	var recommended *int
	switch item.kind {
	case "cover":
		labels = data.Covers
	case "lyrics":
		labels = data.Lyrics
		recommended = data.AI.LyricsIndex
	default:
		recommended = data.AI.TextIndex
		for _, hit := range data.Text {
			labels = append(labels, hit.Label+" · "+hit.Source)
		}
	}
	indices := make([]int, len(labels))
	for i := range indices {
		indices[i] = i
	}
	ui.Text(item.label).Style(s.FontWeight(s.Semibold))
	ui.List(indices, func(i int) int { return i }, func(i int, _ ui.ListRow) {
		label := labels[i]
		if recommended != nil && i == *recommended {
			label = "AI 推荐 · " + label
		}
		ui.Button(label).Style(flatControl(), s.Width(s.Fill), s.Height(40), s.SingleLine(true)).
			OnClick(func() { submit(item.kind, map[string]any{"index": i, "field": item.field}) })
	}).RowHeight(40).Style(s.Width(s.Fill), s.Height(min(280, len(labels)*40)))
}

type singleReviewPreviewData struct {
	Cover  *ui.Bitmap
	Token  int64
	Lyrics string
}

func singleReviewPreview(id string, data *singleReviewState, action string, approve func(int64)) {
	loadExplorePart(action, func(ctx context.Context, action string) (singleReviewPreviewData, error) {
		var preview struct {
			Image  []byte
			Token  int64
			Lyrics string
		}
		err := call(ctx, singleReviewPath, map[string]any{"id": id, "action": action, "revision": data.Revision}, &preview)
		if err != nil || action == "previewLyrics" {
			return singleReviewPreviewData{Lyrics: preview.Lyrics}, err
		}
		bitmap, err := decodeScrapeCover(preview.Image)
		return singleReviewPreviewData{Cover: bitmap, Token: preview.Token}, err
	}, func(preview singleReviewPreviewData) {
		if action == "previewLyrics" {
			ui.Column().Style(s.Width(s.Fill), s.Height(260), s.Overflow(s.ScrollY)).Children(func() {
				ui.Text(preview.Lyrics).Style(s.Width(s.Fill))
			})
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(12)).Children(func() {
			column := s.Of(s.Width(0), s.Grow(1), s.Gap(8))
			square := s.Of(s.Width(s.Fill), s.AspectRatio(1))
			ui.Column().Style(column).Children(func() {
				ui.Text("当前封面")
				coverID := ""
				if data.HasCurrentCover {
					coverID = id
				}
				collectionArtwork(coverID, "暂无封面", 8, square)
			})
			ui.Column().Style(column).Children(func() {
				ui.Text("候选封面")
				artworkTile(func() *ui.Bitmap { return preview.Cover }, "候选封面", 8, ui.Contain, square)
			})
		})
		ui.Button("使用此封面").OnClick(func() { approve(preview.Token) })
	})
}
