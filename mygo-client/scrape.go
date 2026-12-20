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
)

const scrapePath = "/library/scrape"

type scrapeCandidate struct {
	ID, Title, Artist, Album                  string
	MatchedTitle, MatchedArtist, MatchedAlbum string
	HasLyrics, HasCover, HasCurrentCover      bool
	Fields                                    []string
}

type scrapeSnapshot struct {
	Stage, Error, CurrentItem, UndoID string
	Current, Total, UndoCount         int
	UnconfirmedCount                  int
	Revision                          int64
	Undoing                           bool
	Tracks                            []song
	Candidates                        []scrapeCandidate
	Unmatched                         []struct{ ID, Title, Reason string }
	Results                           []struct {
		ID, Title, Status, Error     string
		LibraryUpdated, CoverSkipped bool
	}
}

type scrapeConfirmation struct {
	message string
	label   string
	body    map[string]any
}

type scrapeReviewRequest struct {
	id       string
	revision int64
}

type scrapeCoverReview struct {
	request    scrapeReviewRequest
	hasCurrent bool
	choose     func(int64)
}

type scrapeCoverImage struct {
	bitmap *ui.Bitmap
	token  int64
}

func (v *screen) scrapeScreen(router *ui.Router, openReview func(string)) {
	ui.DynamicOn(func() bool { return router.Path() == "/scrape" }, func(visible bool) {
		if !visible {
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		view := ui.Current()
		busy := ui.NewSignal(false)
		status := ui.NewSignal("")
		picker := ui.NewSignal[*struct{}](nil)
		clear := ui.NewSignal[*struct{}](nil)
		confirm := ui.NewSignal[*scrapeConfirmation](nil)
		review := ui.NewSignal[*scrapeReviewRequest](nil)
		coverReview := ui.NewSignal[*scrapeCoverReview](nil)
		result := ui.NewAsync(func() string { return scrapePath }, func(ctx context.Context, path string) (scrapeSnapshot, error) {
			request, stop := context.WithTimeout(ctx, 8*time.Second)
			defer stop()
			var data scrapeSnapshot
			err := call(request, path, nil, &data)
			return data, err
		})
		refresh := func() {
			if !busy.Get() {
				ui.Refresh(result)
			}
		}
		refreshing := ui.NewSignal(false)
		bindRefresh := func(el ui.Element) {
			el.PullToRefresh(refreshing, func() {
				refreshing.Set(false)
				refresh()
			})
		}
		var stopPoll func()
		var poll func()
		poll = func() {
			data := result.Peek()
			if data.Stage == "matching" || data.Stage == "writing" || data.Undoing {
				refresh()
			}
			stopPoll = view.After(2*time.Second, poll)
		}
		stopPoll = view.After(2*time.Second, poll)
		ui.OnCleanup(func() { stopPoll() })
		send := func(body map[string]any) {
			if busy.Get() {
				return
			}
			busy.Set(true)
			status.Set("")
			go func() {
				request, stop := context.WithTimeout(ctx, 15*time.Second)
				defer stop()
				var data scrapeSnapshot
				err := call(request, scrapePath, body, &data)
				view.Post(func() {
					if ctx.Err() != nil {
						return
					}
					if err != nil {
						status.Set(err.Error())
					} else if body["action"] == "enqueue" {
						view.Toast("已加入待刮削队列")
					}
					busy.Set(false)
					refresh()
				})
			}()
		}
		act := func(action, id string) { send(map[string]any{"action": action, "id": id}) }
		toolTopBar(router, "刮削", nil, nil)
		ui.Dynamic(func() { chartMessage(status.Get()) })
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Padding(0, 16, 16, 16), s.Gap(10)).Children(func() {
			ui.Errored(func(err error, retry func()) {
				chartMessage(err.Error())
				ui.Button("重试").Style(flatControl()).OnClick(retry)
			}, func() {
				ui.Loading(func() { libraryRefreshPlaceholder(func() string { return "" }, bindRefresh) }, func() {
					type writeState struct {
						stage   string
						undoing bool
					}
					ui.Watch(func() writeState {
						data := result.Get()
						return writeState{data.Stage, data.Undoing}
					}, func(current, previous writeState) {
						if current.stage == "result" || previous.stage == "writing" || previous.undoing && !current.undoing {
							select {
							case v.reload <- struct{}{}:
							default:
							}
						}
					})
					ui.Dynamic(func() {
						data := result.Get()
						chartMessage(data.Error)
						if data.Undoing {
							chartMessage("正在恢复标签…")
							return
						}
						if data.UndoID != "" && data.Stage != "matching" && data.Stage != "writing" {
							ui.Button(fmt.Sprintf("撤销写回（%d 首）", data.UndoCount)).Style(flatControl()).Disabled(busy.Get).
								OnClick(func() {
									message := "恢复撤销记录中歌曲写回前的标签和曲库记录？"
									if data.UnconfirmedCount > 0 {
										message += fmt.Sprintf("其中 %d 首写入未确认，恢复时会跳过。", data.UnconfirmedCount)
									}
									confirm.Set(&scrapeConfirmation{
										message: message,
										label:   "恢复标签",
										body:    map[string]any{"action": "undo", "id": data.UndoID},
									})
								})
						}
						switch data.Stage {
						case "queue":
							ui.Button("标签历史").Style(flatControl()).Disabled(busy.Get).
								OnClick(func() { router.Push("/scrape-history") })
							scrapeQueueContent(data.Tracks, busy.Get, act, func() { picker.Set(&struct{}{}) }, func() { clear.Set(&struct{}{}) }, openReview, bindRefresh)
						case "matching":
							ui.Text(fmt.Sprintf("正在匹配 %d / %d", min(data.Current+1, data.Total), data.Total))
							ui.Text(data.CurrentItem).Style(s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
							ui.ProgressBar(float64(data.Current)/float64(max(1, data.Total))).Style(s.Width(s.Fill), s.Height(4))
							ui.Button("停止匹配").Style(flatControl()).Disabled(busy.Get).OnClick(func() { act("stop", "") })
						case "preview":
							ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Overflow(s.Scroll), s.Gap(8)).Children(func() {
								scrapePreviewContent(data, busy.Get, act, confirm.Set, review.Set, coverReview.Set, openReview)
							})
						case "writing":
							chartMessage(fmt.Sprintf("正在写回 %d 首歌曲…", data.Total))
							ui.Button("停止写回").Style(flatControl()).Disabled(busy.Get).OnClick(func() { act("stopWriteback", "") })
						case "result":
							scrapeWritebackResult(data, busy.Get, act)
						}
					})
				})
			})
		})
		ui.DialogFor(picker, func(_ *struct{}, panel ui.Element) {
			v.scrapeSongPicker(panel, result.Peek().Tracks, func(id string) {
				picker.Set(nil)
				act("enqueue", id)
			})
		})
		ui.DialogFor(clear, func(_ *struct{}, panel ui.Element) {
			panel.Label("清空队列").Children(func() {
				ui.Text("清空待匹配队列？歌曲会保留在曲库中。")
				ui.Button("清空队列").OnClick(func() { clear.Set(nil); act("clear", "") })
				ui.Button("取消").Style(flatControl()).OnClick(func() { clear.Set(nil) })
			})
		})
		ui.DialogFor(confirm, func(prompt *scrapeConfirmation, panel ui.Element) {
			panel.Label(prompt.label).Children(func() {
				ui.Text(prompt.message).Style(s.Width(s.Fill), s.MaxLines(4))
				ui.Button(prompt.label).Disabled(busy.Get).OnClick(func() {
					confirm.Set(nil)
					send(prompt.body)
				})
				ui.Button("取消").Style(flatControl()).OnClick(func() { confirm.Set(nil) })
			})
		})
		ui.DialogFor(review, func(item *scrapeReviewRequest, panel ui.Element) {
			panel.Label("歌词候选").Children(func() {
				ui.Text("歌词候选").Style(s.FontSize(18), s.FontWeight(s.Semibold))
				loadExplorePart(*item, func(ctx context.Context, item scrapeReviewRequest) (string, error) {
					var reply struct{ Lyrics string }
					err := call(ctx, scrapePath, map[string]any{"action": "review", "id": item.id, "revision": item.revision}, &reply)
					return reply.Lyrics, err
				}, func(lyrics string) {
					ui.Column().Style(s.Width(s.Fill), s.Height(260), s.Overflow(s.Scroll)).Children(func() {
						ui.Text(lyrics).Style(s.Width(s.Fill))
					})
				})
				ui.Button("关闭").Style(flatControl()).OnClick(func() { review.Set(nil) })
			})
		})
		ui.DialogFor(coverReview, func(item *scrapeCoverReview, panel ui.Element) {
			scrapeCoverReviewPanel(item, panel, busy.Get, func() { coverReview.Set(nil) })
		})
	})
}

func (v *screen) scrapeSongPicker(panel ui.Element, queued []song, add func(string)) {
	query := ui.NewSignal("")
	existing := make(map[string]bool, len(queued))
	for _, track := range queued {
		existing[track.ID] = true
	}
	matches := ui.NewMemoFunc(func() []song {
		library := v.songs.Get()
		if library == nil {
			return nil
		}
		keyword := strings.ToLower(strings.TrimSpace(query.Get()))
		var result []song
		for _, track := range library.Songs {
			if !existing[track.ID] && !strings.HasPrefix(track.ID, "online:") &&
				strings.Contains(strings.ToLower(track.Title+" "+track.Artist+" "+track.Album), keyword) {
				result = append(result, track)
			}
		}
		return result
	}, nil)
	panel.Label("添加曲目").Children(func() {
		ui.Text("添加曲目").Style(s.FontSize(18), s.FontWeight(s.Semibold))
		ui.TextInput(query).Placeholder("搜索曲库").Style(s.Width(s.Fill))
		ui.DynamicOn(func() bool { return len(matches.Get()) == 0 }, func(empty bool) {
			if empty {
				chartMessage("没有可添加的曲目")
			}
		})
		ui.List(matches, func(track song) string { return track.ID }, func(track song, _ ui.ListRow) {
			label := track.Title
			if track.Artist != "" {
				label += " · " + track.Artist
			}
			ui.Button(label).Style(flatControl(), s.Width(s.Fill), s.Height(40), s.SingleLine(true)).
				OnClick(func() { add(track.ID) })
		}).RowHeight(40).Style(s.Width(s.Fill), s.Height(280))
	})
}

func scrapeQueueContent(tracks []song, busy func() bool, act func(string, string), add, clear func(), openReview func(string), bindRefresh func(ui.Element)) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
		ui.Text(fmt.Sprintf("待匹配 · %d 首", len(tracks))).Style(s.Grow(1), s.TextColor(s.Palette.TextMuted))
		ui.Button("添加曲目").Style(flatControl()).Disabled(busy).OnClick(add)
	})
	if len(tracks) == 0 {
		libraryRefreshPlaceholder(func() string { return "还没有待匹配的曲目" }, bindRefresh)
		return
	}
	list := ui.List(tracks, func(track song) string { return track.ID }, func(track song, _ ui.ListRow) {
		ui.Row().Style(s.Width(s.Fill), s.Height(60), s.Align(s.Center), s.Gap(10)).Children(func() {
			coverID := ""
			if track.HasCover {
				coverID = track.ID
			}
			coverTile(coverID, 44, 8, "♪")
			ui.Column().Style(s.Grow(1), s.Width(0)).Children(func() {
				ui.Text(track.Title).Style(s.SingleLine(true))
				ui.Text(track.Artist).Style(s.SingleLine(true), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
			ui.Button("审核").Label("审核 " + track.Title).Style(flatControl()).Disabled(busy).
				OnClick(func() { openReview(track.ID) })
			ui.Button("移出").Label("移出 " + track.Title).Style(flatControl()).Disabled(busy).
				OnClick(func() { act("remove", track.ID) })
		})
	}).RowHeight(60).Style(s.Width(s.Fill), s.Height(0), s.Grow(1))
	bindRefresh(list.Element)
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
		ui.Button("清空队列").Style(flatControl()).Disabled(busy).OnClick(clear)
		ui.Button("开始匹配").Disabled(busy).OnClick(func() { act("start", "") })
	})
}

func scrapePreviewContent(data scrapeSnapshot, busy func() bool, act func(string, string), confirm func(*scrapeConfirmation), review func(*scrapeReviewRequest), reviewCover func(*scrapeCoverReview), openReview func(string)) {
	choices := make(map[string]map[string]*ui.Signal[bool], len(data.Candidates))
	coverTokens := make(map[string]int64)
	selection := func() map[string][]string {
		fields := make(map[string][]string)
		for id, items := range choices {
			for name, checked := range items {
				if checked.Get() {
					fields[id] = append(fields[id], name)
				}
			}
		}
		return fields
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(fmt.Sprintf("匹配预览 · %d 首", len(data.Candidates))).Style(s.Grow(1))
		ui.Button("返回队列").Style(flatControl()).Disabled(busy).OnClick(func() { act("queue", "") })
	})
	for _, candidate := range data.Candidates {
		ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(4), s.Radius(12), s.Background(s.Palette.Surface)).Children(func() {
			ui.Text(candidate.Title).Style(s.FontWeight(s.Semibold), s.SingleLine(true))
			ui.Button("单曲审核").Style(flatControl()).Disabled(busy).OnClick(func() { openReview(candidate.ID) })
			flags := make(map[string]*ui.Signal[bool], len(candidate.Fields))
			choices[candidate.ID] = flags
			for _, field := range []struct{ key, label, before, after string }{
				{"title", "歌名", candidate.Title, candidate.MatchedTitle},
				{"artist", "艺术家", candidate.Artist, candidate.MatchedArtist},
				{"album", "专辑", candidate.Album, candidate.MatchedAlbum},
			} {
				if slices.Contains(candidate.Fields, field.key) {
					old := field.before
					if old == "" {
						old = "空"
					}
					checked := ui.NewSignal(false)
					flags[field.key] = checked
					ui.Checkbox(checked, field.label+"  "+old+" → "+field.after).Disabled(busy)
				}
			}
			if slices.Contains(candidate.Fields, "cover") {
				checked := ui.NewSignal(false)
				flags["cover"] = checked
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Button("对比封面").Style(flatControl()).Disabled(busy).OnClick(func() {
						reviewCover(&scrapeCoverReview{
							request:    scrapeReviewRequest{candidate.ID, data.Revision},
							hasCurrent: candidate.HasCurrentCover,
							choose: func(token int64) {
								coverTokens[candidate.ID] = token
								checked.Set(true)
							},
						})
					})
					ui.DynamicOn(checked.Get, func(selected bool) {
						if selected {
							ui.Button("取消封面选择").Style(flatControl()).Disabled(busy).OnClick(func() { checked.Set(false) })
						}
					})
				})
			}
			if candidate.HasLyrics {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					if slices.Contains(candidate.Fields, "lyrics") {
						checked := ui.NewSignal(false)
						flags["lyrics"] = checked
						ui.Checkbox(checked, "写入歌词").Disabled(busy)
					}
					ui.Button("查看候选歌词").Style(flatControl()).OnClick(func() {
						review(&scrapeReviewRequest{candidate.ID, data.Revision})
					})
				})
			}
		})
	}
	for _, track := range data.Unmatched {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(track.Title+" · "+track.Reason).Style(s.Grow(1), s.Width(0), s.SingleLine(true))
			ui.Button("重试").Style(flatControl()).Disabled(busy).OnClick(func() { act("retry", track.ID) })
			ui.Button("审核").Style(flatControl()).Disabled(busy).OnClick(func() { openReview(track.ID) })
		})
	}
	ui.Button(func() string { return fmt.Sprintf("写回所选（%d 首）", len(selection())) }).
		Disabled(func() bool { return busy() || len(selection()) == 0 }).
		OnClick(func() {
			fields := selection()
			tokens := make(map[string]int64)
			for id, selected := range fields {
				if slices.Contains(selected, "cover") {
					tokens[id] = coverTokens[id]
				}
			}
			confirm(&scrapeConfirmation{
				message: fmt.Sprintf("将所选字段写入 %d 首歌曲的文件标签和曲库记录。", len(fields)),
				label:   "确认写回",
				body:    map[string]any{"action": "apply", "revision": data.Revision, "fields": fields, "coverTokens": tokens},
			})
		})
}

func scrapeWritebackResult(data scrapeSnapshot, busy func() bool, act func(string, string)) {
	ui.Text("写回结果").Style(s.FontSize(18), s.FontWeight(s.Semibold))
	ui.Column().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Overflow(s.Scroll), s.Gap(8)).Children(func() {
		for _, song := range data.Results {
			message := "写回失败"
			switch {
			case song.Status == "success":
				message = "写回成功"
			case song.LibraryUpdated:
				message = "曲库已更新，文件保存失败"
			}
			ui.Text(song.Title+" · "+message).Style(s.Width(s.Fill), s.SingleLine(true))
			if song.Error != "" {
				chartMessage(song.Error)
			}
			if song.CoverSkipped {
				chartMessage("封面未内嵌到音频文件")
			}
		}
	})
	ui.Button("返回队列").Style(flatControl()).Disabled(busy).OnClick(func() { act("queue", "") })
}

func scrapeCoverReviewPanel(item *scrapeCoverReview, panel ui.Element, busy func() bool, close func()) {
	panel.Label("封面对比").Children(func() {
		ui.Text("封面对比").Style(s.FontSize(18), s.FontWeight(s.Semibold))
		column := s.Of(s.Width(0), s.Grow(1), s.Gap(8))
		square := s.Of(s.Width(s.Fill), s.AspectRatio(1))
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(12)).Children(func() {
			ui.Column().Style(column).Children(func() {
				ui.Text("当前封面")
				if !item.hasCurrent {
					artworkTile(func() *ui.Bitmap { return nil }, "暂无封面", 8, ui.Contain, square)
					return
				}
				current := ui.NewAsync(func() string { return item.request.id }, func(ctx context.Context, id string) (*ui.Bitmap, error) {
					artwork, err := fetchArtwork(ctx, id, false)
					return artwork.bitmap, err
				})
				artworkTile(current.Get, "当前封面不可用", 8, ui.Contain, square)
			})
			ui.Column().Style(column).Children(func() {
				ui.Text("候选封面")
				loadExplorePart(item.request, func(ctx context.Context, key scrapeReviewRequest) (scrapeCoverImage, error) {
					var reply struct {
						Image []byte
						Token int64
					}
					err := call(ctx, scrapePath, map[string]any{"action": "reviewCover", "id": key.id, "revision": key.revision}, &reply)
					if err != nil {
						return scrapeCoverImage{}, err
					}
					bitmap, err := decodeScrapeCover(reply.Image)
					return scrapeCoverImage{bitmap: bitmap, token: reply.Token}, err
				}, func(candidate scrapeCoverImage) {
					artworkTile(func() *ui.Bitmap { return candidate.bitmap }, "候选封面不可用", 8, ui.Contain, square)
					ui.Button("使用此封面").Disabled(busy).OnClick(func() { item.choose(candidate.token); close() })
				})
			})
		})
		ui.Button("关闭").Style(flatControl()).OnClick(close)
	})
}

func decodeScrapeCover(data []byte) (*ui.Bitmap, error) {
	size, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || size.Width <= 0 || size.Height <= 0 || size.Width > 16_000_000/size.Height {
		return nil, fmt.Errorf("候选封面格式不受支持或尺寸过大")
	}
	return ui.DecodeBitmapScaled(data, 512)
}
