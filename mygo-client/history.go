package main

import (
	"context"
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type historyEntry struct {
	Song     song
	Subtitle string
	PlayedAt int64
}

type historyRow struct {
	key, heading string
	entry        historyEntry
}

func historyRows(entries []historyEntry, now time.Time) []historyRow {
	weekdays := [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}
	today := now.Format("2006-01-02")
	yesterday := now.AddDate(0, 0, -1).Format("2006-01-02")
	dayAt := func(i int) time.Time { return time.UnixMilli(entries[i].PlayedAt).In(now.Location()) }
	rows := make([]historyRow, 0, len(entries))
	for start := 0; start < len(entries); {
		played := dayAt(start)
		day := played.Format("2006-01-02")
		end := start + 1
		for end < len(entries) && dayAt(end).Format("2006-01-02") == day {
			end++
		}
		label := played.Format("1月2日")
		switch day {
		case today:
			label = "今天"
		case yesterday:
			label = "昨天"
		default:
			label += " " + weekdays[played.Weekday()]
		}
		rows = append(rows, historyRow{key: "day:" + day, heading: fmt.Sprintf("%s · %d 首", label, end-start)})
		for _, entry := range entries[start:end] {
			rows = append(rows, historyRow{key: "song:" + entry.Song.ID, entry: entry})
		}
		start = end
	}
	return rows
}

func (v *screen) historyScreen(router *ui.Router) {
	ui.DynamicOn(func() bool { return router.Path() == "/history" }, func(visible bool) {
		if !visible {
			return
		}
		refresh := ui.NewSignal(0)
		refreshing := ui.NewSignal(false)
		loaded := ui.NewSignal(false)
		status := ui.NewSignal("")
		rows := ui.NewSignalFunc([]historyRow(nil), nil)
		requestRefresh := func() { refresh.Set(refresh.Get() + 1) }
		type historyRequest struct {
			revision int64
			refresh  int
		}
		type historyResult struct {
			rows []historyRow
			err  string
		}
		result := ui.NewAsync(func() historyRequest {
			return historyRequest{revision: v.player.Get().HistoryRevision, refresh: refresh.Get()}
		}, func(ctx context.Context, _ historyRequest) (historyResult, error) {
			request, stop := context.WithTimeout(ctx, 12*time.Second)
			defer stop()
			var data struct{ Entries []historyEntry }
			if err := call(request, "/library/history", nil, &data); err != nil {
				return historyResult{err: err.Error()}, nil
			}
			return historyResult{rows: historyRows(data.Entries, time.Now())}, nil
		})
		ui.WatchFunc(result.Get, func(value, _ historyResult) {
			loaded.Set(true)
			refreshing.Set(false)
			status.Set(value.err)
			if value.err == "" {
				rows.Set(value.rows)
			}
		}, nil)
		ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 16), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Button("返回").Style(flatControl()).OnClick(router.Back)
			ui.Text("历史记录").Style(s.Grow(1), s.FontSize(18), s.FontWeight(s.Semibold))
			ui.Button("刷新").Style(flatControl()).Disabled(refreshing.Get).OnClick(requestRefresh)
		})
		ui.Dynamic(func() { chartMessage(status.Get()) })
		ui.DynamicOn(func() bool { return len(rows.Get()) > 0 }, func(hasHistory bool) {
			if !hasHistory {
				ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Height(0)).PullToRefresh(refreshing, requestRefresh).Children(func() {
					ui.Text(func() string {
						if !loaded.Get() {
							return "正在加载…"
						}
						if status.Get() != "" {
							return ""
						}
						return "暂无历史记录"
					}).Style(s.Width(s.Fill), s.Padding(32, 16), s.TextAlign(s.Center), s.TextColor(s.Palette.TextMuted))
				})
				return
			}
			scroll := ui.NewScrollState()
			list := ui.List(rows, func(row historyRow) string { return row.key }, func(row historyRow, _ ui.ListRow) {
				if row.heading != "" {
					ui.Row().Style(s.Width(s.Fill), s.Height(32), s.Align(s.Center), s.Padding(0, 12), s.Background(s.Palette.Background)).Children(func() {
						ui.Text(row.heading).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
					})
					return
				}
				track := row.entry.Song
				subtitle := row.entry.Subtitle
				if subtitle == "" {
					subtitle = "未知艺术家"
				}
				subtitle += " · " + time.UnixMilli(row.entry.PlayedAt).Local().Format("15:04")
				action := command{"/player/play", map[string]string{"songId": track.ID, "scope": "history"}}
				v.songRowWithActions(track, subtitle, action)
			}).EstimatedRowHeight(songRowHeight).Header(func(row historyRow) bool { return row.heading != "" }).
				KeepOffset(func() bool { return scroll.Y() <= 0 }).
				Style(s.Grow(1), s.Height(0), s.Width(s.Fill), s.Padding(0, 12, 16, 12))
			list.TrackScroll(scroll)
			list.PullToRefresh(refreshing, requestRefresh)
		})
	})
}
