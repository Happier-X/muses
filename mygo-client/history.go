package main

import (
	"context"
	"fmt"
	"strings"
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
	queue        []string
}

func historyRows(entries []historyEntry, now time.Time) []historyRow {
	weekdays := [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}
	today := now.Format("2006-01-02")
	yesterday := now.AddDate(0, 0, -1).Format("2006-01-02")
	dayAt := func(i int) time.Time { return time.UnixMilli(entries[i].PlayedAt).In(now.Location()) }
	queue := make([]string, len(entries))
	for i, entry := range entries {
		queue[i] = entry.Song.ID
	}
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
			rows = append(rows, historyRow{key: "song:" + entry.Song.ID, entry: entry, queue: queue})
		}
		start = end
	}
	return rows
}

func (v *screen) historyScreen(router *ui.Router, scroll *ui.ScrollState) {
	ui.Show(func() bool { return router.Path() == "/history" }, func() {
		rows := ui.NewSignalFunc([]historyRow(nil), nil)
		refreshing, status, requestRefresh := listeningFeed(12*time.Second, func(ctx context.Context, after string) (string, []historyRow, error) {
			revision, entries, err := loadRecent(ctx, after)
			return revision, historyRows(entries, time.Now()), err
		}, rows.Set)
		toolTopBar(router, "历史记录", nil, nil)
		ui.DynamicOn(func() bool { return len(rows.Get()) > 0 }, func(hasHistory bool) {
			if !hasHistory {
				refreshablePlaceholder(refreshing, requestRefresh, func() string {
					if refreshing.Get() {
						return ""
					}
					return "空空如也~"
				}, status.Get)
				return
			}
			ui.Dynamic(func() { chartMessage(status.Get()) })
			list := ui.List(rows, func(row historyRow) string { return row.key }, func(row historyRow, _ ui.ListRow) {
				if row.heading != "" {
					ui.Row().Style(s.Width(s.Fill), s.Height(32), s.Align(s.Center), s.Padding(0, 12), s.Background(s.Palette.Background)).Children(func() {
						ui.Text(row.heading).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
					})
					return
				}
				track := row.entry.Song
				subtitle := row.entry.Subtitle
				if strings.TrimSpace(subtitle) == "" {
					subtitle = "未知艺术家"
				}
				subtitle += " · " + time.UnixMilli(row.entry.PlayedAt).Local().Format("15:04")
				action := command{path: "/player/play", body: map[string]any{"songId": track.ID, "scope": "history", "songIds": row.queue}}
				v.songRowWithSubtitle(track, subtitle, action, func() bool { return v.playerStatus().SongID == track.ID })
			}).EstimatedRowHeight(songRowHeight).
				KeepOffset(func() bool { return scroll.Y() <= 0 }).
				Style(s.Grow(1), s.Height(0), s.Width(s.Fill), s.Padding(0, 12, 16, 12))
			list.TrackScroll(scroll)
			list.PullToRefresh(refreshing, requestRefresh)
		})
	})
}
