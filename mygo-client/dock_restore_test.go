package main

import (
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestDockRestoresDetailAndParent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "navigation.json")
	router := newDockRouter("/search?keyword=春雨")
	selected := ui.NewSignal(collectionSelection{})
	tt := ui.NewTester(func() {
		rememberDockNavigation(path, dockSnapshot{}, ui.NewSignal(router), selected,
			ui.NewSignal(exploreCollection{}), ui.NewSignal[*scrapeReviewSelection](nil))
	}, 400, 600)
	defer tt.Close()
	selected.Set(collectionSelection{field: "albumId", id: "album-1", title: "专辑"})
	router.Push("/collection")
	tt.Frame()
	snapshot := readDockSnapshot(path)
	restored := snapshot.router()
	if snapshot.Collection.ID != "album-1" || restored.Path() != "/collection" || !restored.CanGoBack() {
		t.Fatalf("详情页和专辑编号应一起恢复，实际导航记录为 %v", snapshot.Stack)
	}
	restored.Back()
	if restored.Path() != "/search" || restored.Query("keyword") != "春雨" {
		t.Fatalf("返回后应恢复搜索词，实际为 %q", restored.Location())
	}
}

func TestDockSwipeBackFromLeftEdge(t *testing.T) {
	router := newDockRouter("/explore")
	router.Push("/chart")
	tt := ui.NewTester(func() {
		router.View(func(route *ui.Route) {
			ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				if dockSwipePage(route.Path()) {
					dockSwipeBack(router, route.Path(), nil)
				}
			})
		}).Style(s.Width(s.Fill), s.Height(s.Fill))
	}, 400, 600)
	defer tt.Close()
	tt.Drag(ui.Point{X: 100, Y: 100}, ui.Point{X: 230, Y: 100})
	if router.Path() != "/chart" {
		t.Fatal("内容区横拖应保留当前页面")
	}
	tt.Drag(ui.Point{X: 8, Y: 100}, ui.Point{X: 145, Y: 102})
	tt.Advance(350 * time.Millisecond)
	if router.Path() != "/explore" {
		t.Fatalf("从左缘右滑应返回上一级，实际为 %q", router.Path())
	}
}
