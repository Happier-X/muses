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
	ui.Show(func() bool { return router.Path() == "/statistics" }, func() {
		playingID := ui.NewMemo(func() string {
			player := v.playerStatus()
			if player.IsPlaying {
				return player.SongID
			}
			return ""
		})
		snapshot := ui.NewSignalFunc(playStatistics{}, func(a, b playStatistics) bool {
			return a.TotalListenMS == b.TotalListenMS && a.TotalPlayCount == b.TotalPlayCount &&
				a.EarliestMonth == b.EarliestMonth && maps.Equal(a.Days, b.Days) && slices.Equal(a.TopSongs, b.TopSongs)
		})
		loaded := ui.NewSignal(false)
		updateMonth := func() {
			updateStatisticsMonth(latest, month, time.Now())
		}
		refreshing, status, refresh := listeningFeed(10*time.Second, func(ctx context.Context, after string) (string, playStatistics, error) {
			data, err := loadStatistics(ctx, after)
			return data.Revision, data, err
		}, updateMonth, func(data playStatistics) {
			earliest := statisticsEarliest(data.EarliestMonth, latest.Peek())
			if month.Peek().Before(earliest) {
				month.Set(earliest)
			}
			snapshot.Set(data)
			loaded.Set(true)
		})

		toolTopBar(router, "统计", nil, nil)
		ui.DynamicOn(func() bool {
			data := snapshot.Get()
			return loaded.Get() && data.TotalPlayCount > 0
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
				statisticsContent(snapshot.Get, latest, month, playingID.Get)
			})
		})
	})
}

func updateStatisticsMonth(latest, month *ui.Signal[time.Time], now time.Time) {
	current := statisticsMonth(now)
	selected := month.Peek()
	if selected.Equal(latest.Peek()) || selected.After(current) {
		month.Set(current)
	}
	latest.Set(current)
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

func statisticsContent(stats func() playStatistics, latest, month *ui.Signal[time.Time], playingID func() string) {
	ui.Row().Style(s.Width(s.Fill), s.Height(48), s.Align(s.Center), s.Padding(0, 4),
		s.Background(s.Palette.Surface), s.Radius(12)).Children(func() {
		ui.Button("‹").Label("上个月").Style(flatControl(), s.Size(44)).
			Disabled(func() bool { return !month.Get().After(statisticsEarliest(stats().EarliestMonth, latest.Get())) }).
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
		// 日期键只在切换月份时生成。单日变化不重建日历或其他日期的内容。
		days := make([]func() dailyStatistics, selected.AddDate(0, 1, -1).Day())
		for i := range days {
			key := selected.AddDate(0, 0, i).Format(time.DateOnly)
			days[i] = ui.NewMemo(func() dailyStatistics { return stats().Days[key] }).Get
		}
		type monthSummary struct {
			dailyStatistics
			listenDays int
		}
		total := ui.NewMemo(func() monthSummary {
			var sum monthSummary
			for _, read := range days {
				stat := read()
				sum.ListenMS = addDuration(sum.ListenMS, stat.ListenMS)
				sum.PlayCount = addPlays(sum.PlayCount, stat.PlayCount)
				if stat.ListenMS > 0 || stat.PlayCount > 0 {
					sum.listenDays++
				}
			}
			return sum
		})
		statisticsCalendar(selected, days)
		statisticsCard("本月概览", func() {
			statisticsRow("听歌天数", func() string { return fmt.Sprintf("%d 天", total.Get().listenDays) })
			ui.Divider()
			statisticsRow("听歌时长", func() string { return listenDuration(total.Get().ListenMS) })
			ui.Divider()
			statisticsRow("播放次数", func() string { return fmt.Sprintf("%d 次", total.Get().PlayCount) })
		})
	})
	statisticsCard("累计数据", func() {
		statisticsRow("听歌时长", func() string { return listenDuration(stats().TotalListenMS) })
		ui.Divider()
		statisticsRow("播放次数", func() string { return fmt.Sprintf("%d 次", stats().TotalPlayCount) })
	})
	top := ui.NewMemoFunc(func() []rankedSong { return stats().TopSongs }, slices.Equal[[]rankedSong])
	statisticsCard("高频歌曲", func() {
		ui.Show(func() bool { return len(top.Get()) == 0 }, func() { chartMessage("空空如也~") })
		type item struct {
			rank int
			song rankedSong
		}
		ui.ForStore(func() []item {
			songs := top.Get()
			rows := make([]item, len(songs))
			for i, song := range songs {
				rows[i] = item{i + 1, song}
			}
			return rows
		}, func(r item) string { return r.song.SongID }, func(row *ui.Store[item]) {
			rank := row.Select(func(r *item) int { return r.rank })
			plays := row.Select(func(r *item) int { return r.song.PlayCount })
			ui.Show(func() bool { return rank.Get() > 1 }, func() { ui.Divider() })
			// 换位和次数变化时保留歌曲行，只有元数据变化才重建封面和标题。
			ui.DynamicOn(func() rankedSong {
				song := row.Get().song
				song.PlayCount = 0
				return song
			}, func(song rankedSong) {
				statisticsSong(rank.Get, song, plays.Get,
					func() bool { return song.SongID != "" && song.SongID == playingID() })
			})
		})
	})
}

func statisticsCalendar(month time.Time, days []func() dailyStatistics) {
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
						read := days[day]
						square.Role(ui.RoleText).Label(func() string {
							stat := read()
							return fmt.Sprintf("%d 日，听歌 %s，播放 %d 次", day+1, listenDuration(stat.ListenMS), stat.PlayCount)
						}).Style(s.Background(func() s.Color { return statisticsHeatColor(read().ListenMS) }))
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

func statisticsRow(label string, value func() string) {
	ui.Row().Style(s.Width(s.Fill), s.Height(48), s.Padding(0, 20), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(label).Style(s.Grow(1))
		ui.Text(value).Style(s.TextColor(s.Palette.TextMuted), s.FontWeight(s.Semibold))
	})
}

func statisticsSong(rank func() int, song rankedSong, plays func() int, playing func() bool) {
	ui.Row().Style(s.Width(s.Fill), s.Height(64), s.Padding(0, 12), s.Align(s.Center), s.Gap(10)).Children(func() {
		rankColor := func() s.Color {
			if rank() <= 3 {
				return s.Palette.Accent
			}
			return s.Palette.TextMuted
		}
		ui.Text(func() string { return fmt.Sprint(rank()) }).Style(s.Width(20), s.TextAlign(s.Center), s.TextColor(rankColor))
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
		ui.Text(func() string { return fmt.Sprintf("%d 次", plays()) }).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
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
