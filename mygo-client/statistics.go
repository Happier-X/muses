package main

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type dailyStatistics struct {
	ListenMS  int64
	PlayCount int
}

type rankedSong struct {
	SongID, Title, Subtitle string
	HasCover                bool
	PlayCount               int
}

type playStatistics struct {
	Revision       string
	TotalListenMS  int64
	TotalPlayCount int
	EarliestMonth  string
	Days           map[string]dailyStatistics
	TopSongs       []rankedSong
}

func (v *screen) statisticsScreen(router *ui.Router, scroll *ui.ScrollState) {
	latest := ui.NewSignal(statisticsMonth(time.Now()))
	month := ui.NewSignal(latest.Peek())
	ui.DynamicOn(func() bool { return router.Path() == "/statistics" }, func(visible bool) {
		if !visible {
			return
		}
		playingID := ui.NewMemo(func() string {
			player := v.player.Get()
			if player.IsPlaying {
				return player.SongID
			}
			return ""
		})
		type statisticsRequest struct {
			after    string
			sequence int
		}
		type statisticsResult struct {
			request statisticsRequest
			data    playStatistics
			err     string
		}
		request := ui.NewSignal(statisticsRequest{})
		stats := ui.NewAsync(request.Get, func(ctx context.Context, key statisticsRequest) (statisticsResult, error) {
			timeout := 10 * time.Second
			var body any
			if key.after != "" {
				timeout = 30 * time.Second
				body = map[string]string{"after": key.after}
			}
			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			var result playStatistics
			err := call(ctx, "/library/statistics", body, &result)
			return statisticsResult{request: key, data: result, err: message(err)}, nil
		})
		snapshot := ui.NewSignalFunc(playStatistics{}, func(a, b playStatistics) bool {
			return a.TotalListenMS == b.TotalListenMS && a.TotalPlayCount == b.TotalPlayCount &&
				a.EarliestMonth == b.EarliestMonth && maps.Equal(a.Days, b.Days) && slices.Equal(a.TopSongs, b.TopSongs)
		})
		loaded := ui.NewSignal(false)
		refreshing := ui.NewSignal(true)
		status := ui.NewSignal("")
		updateMonth := func() {
			current := statisticsMonth(time.Now())
			if month.Get().Equal(latest.Get()) || month.Get().After(current) {
				month.Set(current)
			}
			latest.Set(current)
		}
		nextRequest := func(after string) {
			request.Set(statisticsRequest{after: after, sequence: request.Peek().sequence + 1})
		}
		view := ui.Current()
		ui.WatchFunc(stats.Get, func(result, _ statisticsResult) {
			if result.request != request.Peek() {
				return
			}
			refreshing.Set(false)
			status.Set(result.err)
			if result.err != "" {
				if result.request.after != "" {
					cancel := view.After(3*time.Second, func() {
						if request.Peek() == result.request {
							nextRequest(result.request.after)
						}
					})
					ui.OnCleanup(cancel)
				}
				return
			}
			if result.request.after == "" || result.data.Revision != result.request.after {
				updateMonth()
				earliest := statisticsEarliest(result.data.EarliestMonth, latest.Get())
				if month.Get().Before(earliest) {
					month.Set(earliest)
				}
				snapshot.Set(result.data)
				loaded.Set(true)
			}
			if result.data.Revision != "" {
				nextRequest(result.data.Revision)
			}
		}, nil)
		refresh := func() {
			refreshing.Set(true)
			nextRequest("")
		}

		toolTopBar(router, "统计", nil, nil)
		ui.DynamicOn(func() bool {
			data := snapshot.Get()
			return loaded.Get() && (data.TotalPlayCount != 0 || data.TotalListenMS != 0)
		}, func(hasData bool) {
			if !hasData {
				refreshablePlaceholder(refreshing, refresh, func() string {
					if !loaded.Get() {
						return ""
					}
					return "空空如也~"
				}, status.Get)
				return
			}
			ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Direction(s.Vertical), s.Overflow(s.Scroll), s.Padding(0, 12, 16, 12), s.Gap(12)).
				TrackScroll(scroll).PullToRefresh(refreshing, refresh).Children(func() {
				ui.Dynamic(func() {
					if status.Get() != "" {
						chartMessage(status.Get())
						ui.Button("重试").Style(flatControl()).Disabled(refreshing.Get).OnClick(refresh)
					}
				})
				ui.Dynamic(func() { statisticsContent(snapshot.Get(), latest, month, playingID.Get) })
			})
		})
	})
}

func statisticsMonth(date time.Time) time.Time {
	return time.Date(date.Year(), date.Month(), 1, 0, 0, 0, 0, date.Location())
}

func statisticsEarliest(value string, latest time.Time) time.Time {
	earliest, err := time.ParseInLocation("2006-01", value, latest.Location())
	if err != nil || earliest.After(latest) {
		return latest
	}
	return earliest
}

func statisticsContent(stats playStatistics, latest, month *ui.Signal[time.Time], playingID func() string) {
	ui.Row().Style(s.Width(s.Fill), s.Height(48), s.Align(s.Center), s.Padding(0, 4),
		s.Background(s.Palette.Surface), s.Radius(12)).Children(func() {
		ui.Button("‹").Label("上个月").Style(flatControl(), s.Size(44)).
			Disabled(func() bool { return !month.Get().After(statisticsEarliest(stats.EarliestMonth, latest.Get())) }).
			OnClick(func() { month.Set(month.Get().AddDate(0, -1, 0)) })
		ui.Text(func() string {
			date := month.Get()
			return fmt.Sprintf("%d 年 %d 月", date.Year(), date.Month())
		}).Style(s.Grow(1), s.Width(0), s.TextAlign(s.Center), s.FontWeight(s.Semibold))
		ui.Button("›").Label("下个月").Style(flatControl(), s.Size(44)).
			Disabled(func() bool { return !month.Get().Before(latest.Get()) }).
			OnClick(func() { month.Set(month.Get().AddDate(0, 1, 0)) })
	})

	ui.DynamicOn(month.Get, func(selected time.Time) {
		days := selected.AddDate(0, 1, -1).Day()
		daily := make([]dailyStatistics, days)
		var listenMS int64
		var listenDays, playCount int
		for i := range daily {
			stat := stats.Days[selected.AddDate(0, 0, i).Format(time.DateOnly)]
			daily[i] = stat
			listenMS += stat.ListenMS
			playCount += stat.PlayCount
			if stat.ListenMS > 0 || stat.PlayCount > 0 {
				listenDays++
			}
		}
		statisticsCalendar(selected, daily)
		statisticsCard("本月概览", func() {
			statisticsRow("听歌天数", fmt.Sprintf("%d 天", listenDays))
			ui.Divider()
			statisticsRow("听歌时长", listenDuration(listenMS))
			ui.Divider()
			statisticsRow("播放次数", fmt.Sprintf("%d 次", playCount))
		})
	})
	statisticsCard("累计数据", func() {
		statisticsRow("听歌时长", listenDuration(stats.TotalListenMS))
		ui.Divider()
		statisticsRow("播放次数", fmt.Sprintf("%d 次", stats.TotalPlayCount))
	})
	statisticsCard("高频歌曲", func() {
		if len(stats.TopSongs) == 0 {
			chartMessage("空空如也~")
		}
		for i, song := range stats.TopSongs {
			if i > 0 {
				ui.Divider()
			}
			statisticsSong(i+1, song, func() bool { return song.SongID != "" && song.SongID == playingID() })
		}
	})
}

func statisticsCalendar(month time.Time, days []dailyStatistics) {
	cell := s.Of(s.Grow(1), s.Width(0))
	offset := (int(month.Weekday()) + 6) % 7
	ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Surface), s.Radius(12), s.Padding(12, 16), s.Gap(4)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			for _, weekday := range []string{"一", "二", "三", "四", "五", "六", "日"} {
				ui.Text(weekday).Style(cell, s.TextAlign(s.Center), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			}
		})
		for start := 0; start < offset+len(days); start += 7 {
			ui.Row().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				for col := range 7 {
					day := start + col - offset
					square := ui.Box().Style(cell, s.AspectRatio(1), s.Radius(6))
					if day >= 0 && day < len(days) {
						stat := days[day]
						square.Role(ui.RoleText).Label(fmt.Sprintf("%d 日，听歌 %s，播放 %d 次", day+1, listenDuration(stat.ListenMS), stat.PlayCount)).
							Style(s.Background(statisticsHeatColor(stat.ListenMS)))
					}
				}
			})
		}
	})
}

func statisticsHeatColor(ms int64) s.Color {
	switch {
	case ms >= 60*60_000:
		return s.Palette.Accent
	case ms >= 30*60_000:
		return s.Palette.Accent.Alpha(.78)
	case ms >= 15*60_000:
		return s.Palette.Accent.Alpha(.55)
	case ms > 0:
		return s.Palette.Accent.Alpha(.30)
	default:
		return s.Palette.Text.Alpha(.06)
	}
}

func statisticsCard(title string, rows func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Text(title).Style(s.Padding(0, 8), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Surface), s.Radius(12)).Children(rows)
	})
}

func statisticsRow(label, value string) {
	ui.Row().Style(s.Width(s.Fill), s.Height(48), s.Padding(0, 20), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(label).Style(s.Grow(1))
		ui.Text(value).Style(s.TextColor(s.Palette.TextMuted), s.FontWeight(s.Semibold))
	})
}

func statisticsSong(rank int, song rankedSong, playing func() bool) {
	ui.Row().Style(s.Width(s.Fill), s.Height(64), s.Padding(0, 12), s.Align(s.Center), s.Gap(10)).Children(func() {
		rankColor := s.Palette.TextMuted
		if rank <= 3 {
			rankColor = s.Palette.Accent
		}
		ui.Text(fmt.Sprint(rank)).Style(s.Width(20), s.TextAlign(s.Center), s.TextColor(rankColor))
		coverID := ""
		if song.HasCover {
			coverID = song.SongID
		}
		coverTile(coverID, 44, 8, "♪")
		ui.Column().Style(s.Grow(1), s.Width(0), s.Gap(2)).Children(func() {
			songRowText(song.Title, 15, 20, func() s.Color { return s.Palette.Text }, playing, s.Width(s.Fill))
			if strings.TrimSpace(song.Subtitle) != "" {
				songRowText(song.Subtitle, 12, 16, func() s.Color { return s.Palette.TextMuted }, playing, s.Width(s.Fill))
			}
		})
		ui.Text(fmt.Sprintf("%d 次", song.PlayCount)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
}

func listenDuration(ms int64) string {
	minutes := ms / 60_000
	switch {
	case ms <= 0:
		return "0 分钟"
	case minutes == 0:
		return "不到 1 分钟"
	case minutes < 60:
		return fmt.Sprintf("%d 分钟", minutes)
	case minutes%60 == 0:
		return fmt.Sprintf("%d 小时", minutes/60)
	default:
		return fmt.Sprintf("%d 小时 %d 分", minutes/60, minutes%60)
	}
}
