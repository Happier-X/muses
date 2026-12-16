package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const scrapePath = "/library/scrape"

type scrapeCandidate struct {
	ID, Title, Artist, Album                  string
	MatchedTitle, MatchedArtist, MatchedAlbum string
	HasLyrics, HasCover                       bool
}

type scrapeSnapshot struct {
	Stage, Error, CurrentItem string
	Current, Total            int
	Tracks                    []song
	Candidates                []scrapeCandidate
	Unmatched                 []struct{ ID, Title, Reason string }
}

func (v *screen) scrapeScreen(router *ui.Router) {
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
		var stopPoll func()
		var poll func()
		poll = func() {
			if result.Peek().Stage == "matching" {
				refresh()
			}
			stopPoll = view.After(2*time.Second, poll)
		}
		stopPoll = view.After(2*time.Second, poll)
		ui.OnCleanup(func() { stopPoll() })
		act := func(action, id string) {
			if busy.Get() {
				return
			}
			busy.Set(true)
			status.Set("")
			go func() {
				request, stop := context.WithTimeout(ctx, 15*time.Second)
				defer stop()
				var data scrapeSnapshot
				err := call(request, scrapePath, map[string]string{"action": action, "id": id}, &data)
				view.Post(func() {
					if ctx.Err() != nil {
						return
					}
					if err != nil {
						status.Set(err.Error())
					} else if action == "enqueue" {
						view.Toast("已加入待刮削队列")
					}
					busy.Set(false)
					refresh()
				})
			}()
		}
		ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Align(s.Center), s.Gap(12), s.Padding(0, 16)).Children(func() {
			ui.Button("返回").Style(flatControl()).OnClick(router.Back)
			ui.Text("刮削").Style(s.Grow(1), s.FontSize(18), s.FontWeight(s.Semibold))
			ui.Button("刷新").Style(flatControl()).Disabled(busy.Get).OnClick(refresh)
		})
		ui.Dynamic(func() { chartMessage(status.Get()) })
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Padding(0, 16, 16, 16), s.Gap(10)).Children(func() {
			ui.Errored(func(err error, retry func()) {
				chartMessage(err.Error())
				ui.Button("重试").Style(flatControl()).OnClick(retry)
			}, func() {
				ui.Loading(func() { chartMessage("正在加载…") }, func() {
					ui.Dynamic(func() {
						data := result.Get()
						chartMessage(data.Error)
						switch data.Stage {
						case "queue":
							scrapeQueueContent(data.Tracks, busy.Get, act, func() { picker.Set(&struct{}{}) }, func() { clear.Set(&struct{}{}) })
						case "matching":
							ui.Text(fmt.Sprintf("正在匹配 %d / %d", min(data.Current+1, data.Total), data.Total))
							ui.Text(data.CurrentItem).Style(s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
							ui.ProgressBar(float64(data.Current)/float64(max(1, data.Total))).Style(s.Width(s.Fill), s.Height(4))
							ui.Button("停止匹配").Style(flatControl()).Disabled(busy.Get).OnClick(func() { act("stop", "") })
						case "preview":
							ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Overflow(s.ScrollY), s.Gap(8)).Children(func() {
								scrapePreviewContent(data, busy.Get, act)
							})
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

func scrapeQueueContent(tracks []song, busy func() bool, act func(string, string), add, clear func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
		ui.Text(fmt.Sprintf("待匹配 · %d 首", len(tracks))).Style(s.Grow(1), s.TextColor(s.Palette.TextMuted))
		ui.Button("添加曲目").Style(flatControl()).Disabled(busy).OnClick(add)
	})
	if len(tracks) == 0 {
		chartMessage("还没有待匹配的曲目")
		return
	}
	ui.List(tracks, func(track song) string { return track.ID }, func(track song, _ ui.ListRow) {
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
			ui.Button("移出").Label("移出 " + track.Title).Style(flatControl()).Disabled(busy).
				OnClick(func() { act("remove", track.ID) })
		})
	}).RowHeight(60).Style(s.Width(s.Fill), s.Height(0), s.Grow(1))
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
		ui.Button("清空队列").Style(flatControl()).Disabled(busy).OnClick(clear)
		ui.Button("开始匹配").Disabled(busy).OnClick(func() { act("start", "") })
	})
}

func scrapePreviewContent(data scrapeSnapshot, busy func() bool, act func(string, string)) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(fmt.Sprintf("匹配预览 · %d 首", len(data.Candidates))).Style(s.Grow(1))
		ui.Button("返回队列").Style(flatControl()).Disabled(busy).OnClick(func() { act("queue", "") })
	})
	for _, candidate := range data.Candidates {
		ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(4), s.Radius(12), s.Background(s.Palette.Surface)).Children(func() {
			ui.Text(candidate.Title).Style(s.FontWeight(s.Semibold), s.SingleLine(true))
			for _, field := range []struct{ label, before, after string }{
				{"歌名", candidate.Title, candidate.MatchedTitle},
				{"艺术家", candidate.Artist, candidate.MatchedArtist},
				{"专辑", candidate.Album, candidate.MatchedAlbum},
			} {
				if field.after != "" && field.before != field.after {
					old := field.before
					if old == "" {
						old = "空"
					}
					ui.Text(field.label + "  " + old + " → " + field.after).Style(s.FontSize(13))
				}
			}
			if candidate.HasCover {
				ui.Text("找到封面候选").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			}
			if candidate.HasLyrics {
				ui.Text("找到歌词候选").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			}
		})
	}
	for _, track := range data.Unmatched {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(track.Title+" · "+track.Reason).Style(s.Grow(1), s.Width(0), s.SingleLine(true))
			ui.Button("重试").Style(flatControl()).Disabled(busy).OnClick(func() { act("retry", track.ID) })
		})
	}
}
