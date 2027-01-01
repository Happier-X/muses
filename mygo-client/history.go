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
	day, heading string
	entry        historyEntry
}

// 分开日期和歌曲编号，避免为每首歌拼接前缀，也允许歌曲编号恰好是日期。
type historyKey struct {
	id    string
	isDay bool
}

func (row historyRow) key() historyKey {
	if row.day != "" {
		return historyKey{id: row.day, isDay: true}
	}
	return historyKey{id: row.entry.Song.ID}
}

type historySnapshot struct {
	rows  []historyRow
	queue []string
}

func historyRows(entries []historyEntry, now time.Time) *historySnapshot {
	weekdays := [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}
	today := now.Format("2006-01-02")
	yesterday := now.AddDate(0, 0, -1).Format("2006-01-02")
	dayAt := func(i int) time.Time { return time.UnixMilli(entries[i].PlayedAt).In(now.Location()) }
	queue := make([]string, len(entries))
	// 近 183 天的记录还需要额外的日期标题，预留空间避免整表扩容。
	rows := make([]historyRow, 0, len(entries)+min(len(entries), 184))
	for start := 0; start < len(entries); {
		played := dayAt(start)
		day := played.Format("2006-01-02")
		year, month, date := played.Date()
		end := start + 1
		for end < len(entries) {
			y, m, d := dayAt(end).Date()
			if y != year || m != month || d != date {
				break
			}
			end++
		}
		var label string
		switch day {
		case today:
			label = "今天"
		case yesterday:
			label = "昨天"
		default:
			label = played.Format("1月2日") + " " + weekdays[played.Weekday()]
		}
		rows = append(rows, historyRow{day: day, heading: fmt.Sprintf("%s · %d 首", label, end-start)})
		for i, entry := range entries[start:end] {
			queue[start+i] = entry.Song.ID
			rows = append(rows, historyRow{entry: entry})
		}
		start = end
	}
	return &historySnapshot{rows: rows, queue: queue}
}

// 日期也是历史分组的一部分。跨日后沿用现有轮询重新读取，更新日期标题和保留期限。
func readHistory(ctx context.Context, after string, now func() time.Time,
	load func(context.Context, string) (string, []historyEntry, error)) (string, *historySnapshot, error) {
	day, revision, ok := strings.Cut(after, ":")
	if !ok || day != now().Format("2006-01-02") {
		revision = ""
	}
	next, entries, err := load(ctx, revision)
	if err != nil {
		return "", nil, err
	}
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	if revision != "" && next == revision {
		// 等待期间可能跨日，保留原日期让下轮立即重读。
		return after, nil, nil
	}
	at := now()
	if next != "" {
		next = at.Format("2006-01-02") + ":" + next
	}
	return next, historyRows(entries, at), nil
}

func (v *screen) historyScreen(router *ui.Router, scroll *ui.ScrollState) {
	ui.Show(func() bool { return router.Path() == "/history" }, func() {
		data := ui.NewSignal(&historySnapshot{})
		refreshing, status, requestRefresh := listeningFeed(12*time.Second, func(ctx context.Context, after string) (string, *historySnapshot, error) {
			return readHistory(ctx, after, time.Now, loadRecent)
		}, nil, data.Set)
		toolTopBar(router, "历史记录", nil, nil)
		ui.DynamicOn(func() bool { return len(data.Get().rows) > 0 }, func(hasHistory bool) {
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
			list := v.historyList(data, scroll)
			list.PullToRefresh(refreshing, requestRefresh)
		})
	})
}

func (v *screen) historyList(data *ui.Signal[*historySnapshot], scroll *ui.ScrollState) *ui.ListElement[historyRow, historyKey] {
	list := ui.List(func() []historyRow { return data.Get().rows }, historyRow.key, func(row historyRow, _ ui.ListRow) {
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
		// 保留未变化的行，点击时读取本次展示的队列，避免沿用建行时的顺序。
		v.songRowButton(track, subtitle, func() {
			v.send(command{path: "/player/play", body: map[string]any{"songId": track.ID, "scope": "history", "songIds": data.Peek().queue}})
		}, func() bool { return v.playerStatus().SongID == track.ID }, false, func() bool { return false }, "")
	}).EstimatedRowHeight(songRowHeight).
		KeepOffset(func() bool { return scroll.Y() <= 0 }).
		Style(s.Grow(1), s.Height(0), s.Width(s.Fill), s.Padding(0, 12, 16, 12))
	list.TrackScroll(scroll)
	return list
}
