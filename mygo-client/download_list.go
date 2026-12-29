package main

import (
	"context"
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func downloadCover(ctx context.Context, id string) (*ui.Bitmap, error) {
	artwork, _ := fetchArtwork(ctx, id, false)
	return artwork.bitmap, ctx.Err()
}

// 进度刷新复用不可变的行切片，界面线程无需逐项比较。重新分组后仍按内容判断。
func sameDownloadRows(a, b []downloadListRow) bool {
	if len(a) != len(b) {
		return false
	}
	return len(a) == 0 || &a[0] == &b[0] || slices.Equal(a, b)
}

func downloadQueueContent(model func() *downloadListModel, playingID func() string, expanded *ui.Set[string], busy, preparingFavorites func() bool, act func(string, string), more func(string), loadCover func(context.Context, string) (*ui.Bitmap, error)) ui.Element {
	rows := ui.NewMemoFunc(func() []downloadListRow { return model().rows }, sameDownloadRows)
	list := ui.List(rows, func(row downloadListRow) downloadRowKey { return row.key }, func(row downloadListRow, _ ui.ListRow) {
		id := row.key.id
		ui.Column().Style(s.Width(s.Fill), s.PaddingBottom(8), s.Gap(8)).Children(func() {
			switch row.key.kind {
			case "header":
				ui.DynamicOn(func() downloadListHeader { return model().header }, func(header downloadListHeader) {
					downloadHeader(header, busy, preparingFavorites, act)
				})
			case "empty":
				ui.Text("还没有下载任务").Style(s.Width(s.Fill), s.Padding(64, 0), s.TextAlign(s.Center), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			case "group":
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.PaddingTop(10)).Children(func() {
					ui.Text(id).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
					ui.Text(fmt.Sprint(row.count)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				})
			case "upload":
				type uploadRow struct {
					task      pendingScrapeUpload
					uploading bool
				}
				ui.DynamicOn(func() uploadRow { m := model(); return uploadRow{m.upload(id), m.header.uploading} }, func(r uploadRow) {
					if r.task.ID != "" {
						scrapeUploadRow(r.task, r.uploading, busy, act)
					}
				})
			case "task":
				task := ui.NewMemo(func() downloadTask { return model().task(id) })
				// 行离开渲染范围时 MyGo 取消请求，字节数变化不重新解码封面。
				cover := ui.NewAsync(func() string { return task.Get().CoverID }, func(ctx context.Context, key string) (*ui.Bitmap, error) {
					if key == "" {
						return nil, nil
					}
					return loadCover(ctx, key)
				})
				progress := ui.NewMemo(func() downloadProgressText { return task.Get().progress() })
				ui.DynamicOn(func() downloadTask {
					t := task.Get()
					t.Bytes, t.TotalBytes = 0, 0
					return t
				}, func(t downloadTask) {
					if t.ID == "" {
						return
					}
					downloadTaskRow(t, progress.Get, func() bool { return t.SongID != "" && t.SongID == playingID() }, cover.Get, expanded, busy, act, more)
				})
			}
		})
	}).EstimatedRowHeight(120).Style(s.Width(s.Fill), s.Height(0), s.Grow(1))
	return list.Element
}
