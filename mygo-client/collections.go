package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type collection struct {
	ID, Title, Artist, Name, CoverSongID string
	SongCount, Year                    int
}

func (c collection) cardTitle() string {
	if c.Name != "" {
		return c.Name
	}
	return c.Title
}

func (c collection) cardSubtitle() string {
	parts := []string{fmt.Sprintf("%d 首", c.SongCount)}
	if c.Year > 0 {
		parts = append(parts, strconv.Itoa(c.Year))
	}
	if c.Artist != "" {
		parts = append(parts, c.Artist)
	}
	return strings.Join(parts, " ")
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
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text("曲库").Style(s.FontSize(18), s.FontWeight(s.Semibold), s.Grow(1))
		ui.Select(selected, []string{"歌曲", "专辑", "艺术家"}).Style(flatControl(), s.Height(40), s.MinWidth(0), s.FontSize(16))
		ui.Button("我的").Style(flatControl()).OnClick(func() { router.Push("/mine") })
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
			open := func(item collection) {
				selected.Set(collectionSelection{field: field, id: item.ID, title: item.label()})
				router.Push("/collection")
			}
			ui.GridView(items, func(item collection) string { return item.ID }, func(item collection, _ ui.ListRow) {
				ui.Button("").Label(item.label()).OnClick(func() { open(item) }).Style(flatControl(),
					s.Width(s.Fill), s.Height(s.Fill), s.Radius(12), s.Padding(12), s.Background(s.Palette.Surface)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(12)).Children(func() {
						collectionArtwork(item.CoverSongID, "♪", 8, s.Of(s.Width(s.Fill), s.Grow(1), s.Height(0)))
						ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
							ui.Text(item.cardTitle()).Style(s.FontSize(17), s.LineHeight(1.3), s.FontWeight(s.Semibold), s.SingleLine(true))
							ui.Text(item.cardSubtitle()).Style(s.FontSize(13), s.LineHeight(1.35), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
						})
					})
				})
			}).CellSize(140, 204).OnActivate(open).ItemLabel(collection.label).
				Style(s.Grow(1), s.Height(0), s.Width(s.Fill), s.Gap(16), s.Padding(0, 16, 16, 16))
		})
	})
}

func (v *screen) collectionDetail(router *ui.Router, selected *ui.Signal[collectionSelection]) {
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 16), s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Button("返回列表").Style(flatControl()).OnClick(router.Back)
		ui.Text(func() string { return selected.Get().title }).Style(s.Grow(1), s.Width(0), s.FontSize(18), s.SingleLine(true), s.FontWeight(s.Semibold))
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
			}).RowHeight(songRowHeight).Style(s.Grow(1), s.Height(0), s.Width(s.Fill), s.Padding(0, 12))
		})
	})
}
