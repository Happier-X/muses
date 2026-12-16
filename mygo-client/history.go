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
	refresh := ui.NewSignal(0)
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 16), s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Button("返回曲库").Style(flatControl()).OnClick(router.Back)
		ui.Text("历史记录").Style(s.Grow(1), s.FontSize(18), s.FontWeight(s.Semibold))
		ui.Button("刷新").Style(flatControl()).OnClick(func() { refresh.Set(refresh.Get() + 1) })
	})
	type historyRequest struct {
		visible       bool
		revision      int64
		refreshNumber int
	}
	ui.DynamicOn(func() historyRequest {
		if router.Path() != "/history" {
			return historyRequest{}
		}
		return historyRequest{true, v.player.Get().HistoryRevision, refresh.Get()}
	}, func(request historyRequest) {
		if !request.visible {
			return
		}
		loadPart("/library/history", func(ctx context.Context, path string) ([]historyEntry, error) {
			var result struct{ Entries []historyEntry }
			err := call(ctx, path, nil, &result)
			return result.Entries, err
		}, func(entries []historyEntry) {
			if len(entries) == 0 {
				ui.Text("暂无历史记录").Style(s.Padding(0, 16), s.TextColor(s.Palette.TextMuted))
				return
			}
			ui.List(historyRows(entries, time.Now()), func(row historyRow) string { return row.key }, func(row historyRow, _ ui.ListRow) {
				if row.heading != "" {
					ui.Text(row.heading).Style(s.Padding(0, 12), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
					return
				}
				track := row.entry.Song
				subtitle := row.entry.Subtitle
				if subtitle == "" {
					subtitle = "未知艺术家"
				}
				subtitle += " · " + time.UnixMilli(row.entry.PlayedAt).Local().Format("15:04")
				action := command{"/player/play", map[string]string{"songId": track.ID, "scope": "history"}}
				v.songRowWithSubtitle(track, subtitle, action, func() bool { return v.player.Get().SongID == track.ID })
			}).RowHeight(songRowHeight).Style(s.Grow(1), s.Height(0), s.Width(s.Fill), s.Padding(0, 12))
		})
	})
}
