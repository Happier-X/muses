package main

import (
	"context"
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type collection struct {
	ID, Title, Artist, Name string
	SongCount               int
}

func (c collection) label() string {
	if c.Name != "" {
		return c.Name
	}
	if c.Artist != "" {
		return c.Title + " · " + c.Artist
	}
	return c.Title
}

type collectionSelection struct {
	field, id, title string
}

func libraryHeader(router *ui.Router, category string) {
	selected := ui.NewSignal(category)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text("曲库").Style(s.FontSize(23), s.FontWeight(s.Bold), s.Grow(1))
		ui.Select(selected, []string{"歌曲", "专辑", "艺术家"})
	})
	ui.Effect(func() {
		name := selected.Get()
		if name == category {
			return
		}
		path := "/"
		switch name {
		case "专辑":
			path = "/albums"
		case "艺术家":
			path = "/artists"
		}
		selected.Set(category)
		router.Replace(path)
	})
}

func loadCollections(ctx context.Context, path string) ([]collection, error) {
	var result struct{ Albums, Artists []collection }
	err := call(ctx, "/library"+path, nil, &result)
	if path == "/albums" {
		return result.Albums, err
	}
	return result.Artists, err
}

func browseCollections(router *ui.Router, selected *ui.Signal[collectionSelection], path, title, field string) {
	ui.DynamicOn(func() bool { return router.Path() == path }, func(visible bool) {
		if !visible {
			return
		}
		loadPart(path, loadCollections, func(items []collection) {
			if len(items) == 0 {
				ui.Text("暂无" + title)
				return
			}
			ui.List(items, func(item collection) string { return item.ID }, func(item collection, _ ui.ListRow) {
				ui.Row().Style(s.Width(s.Fill), s.Height(52), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(item.label()).Style(s.Grow(1), s.Width(0), s.SingleLine(true))
					ui.Text(fmt.Sprintf("%d 首", item.SongCount))
					ui.Button("查看").OnClick(func() {
						selected.Set(collectionSelection{field: field, id: item.ID, title: item.label()})
						router.Push("/collection")
					})
				})
			}).RowHeight(52).Style(s.Grow(1), s.Height(0), s.Width(s.Fill))
		})
	})
}

func (v *screen) collectionDetail(router *ui.Router, selected *ui.Signal[collectionSelection]) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Button("返回列表").OnClick(router.Back)
		ui.Text(func() string { return selected.Get().title }).Style(s.Grow(1), s.Width(0), s.SingleLine(true), s.FontWeight(s.Bold))
	})
	ui.DynamicOn(func() collectionSelection {
		if router.Path() != "/collection" {
			return collectionSelection{}
		}
		return selected.Get()
	}, func(selection collectionSelection) {
		if selection.id == "" {
			return
		}
		loadPart(selection.id, func(ctx context.Context, id string) (library, error) {
			var data library
			err := collectionSongs(ctx, selection.field, id, &data)
			return data, err
		}, func(data library) {
			if len(data.Songs) == 0 {
				ui.Text("暂无曲目")
				return
			}
			ui.List(data.Songs, func(t song) string { return t.ID }, func(t song, _ ui.ListRow) {
				action := command{"/player/play", map[string]string{"songId": t.ID, selection.field: selection.id}}
				v.songRow(t, action)
			}).RowHeight(60).Style(s.Grow(1), s.Height(0), s.Width(s.Fill))
		})
	})
}
