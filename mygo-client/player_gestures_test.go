package main

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestDockSearchIsTopLevelAndPreservesLibraryKeyword(t *testing.T) {
	var router *ui.Router
	tt := ui.NewTester(func() {
		navigation := ui.NewSignal(newDockRouter("/"))
		ui.DynamicOn(navigation.Get, func(current *ui.Router) {
			router = current
			current.View(func(_ *ui.Route) {})
			dockSearchButton(current, func() string { return " 春雨 +" }, func(target string) { navigation.Set(newDockRouter(target)) })
		})
	}, 400, 600)
	defer checkAndCloseUI(t, tt)
	if err := tt.Click("搜索"); err != nil {
		t.Fatal(err)
	}
	if router.Path() != "/search" || router.Query("keyword") != "春雨 +" || router.CanGoBack() {
		t.Fatalf("底栏搜索应替换一级页面并带入曲库搜索词，实际为 %q", router.Location())
	}
	router.Push("/collection")
	router.Back()
	if router.Path() != "/search" || router.CanGoBack() {
		t.Fatalf("搜索详情应返回搜索首页，实际为 %q", router.Location())
	}
}

func TestDockNavigationFromDetails(t *testing.T) {
	var router *ui.Router
	tt := ui.NewTester(func() {
		navigation := ui.NewSignal(newDockRouter("/explore"))
		ui.DynamicOn(navigation.Get, func(current *ui.Router) {
			router = current
			current.View(func(_ *ui.Route) {})
			bottomNavigation(current, func() string { return "" }, func(target string) { navigation.Set(newDockRouter(target)) })
		})
	}, 400, 600)
	defer checkAndCloseUI(t, tt)

	router.Push("/charts")
	router.Push("/chart")
	if err := tt.Click("首页"); err != nil {
		t.Fatal(err)
	}
	if router.Path() != "/explore" || router.CanGoBack() || router.CanGoForward() {
		t.Fatalf("详情页点击所属栏目应返回其首页，实际为 %q", router.Location())
	}

	router.Push("/charts")
	router.Push("/chart")
	if err := tt.Click("我的"); err != nil {
		t.Fatal(err)
	}
	if router.Path() != "/mine" || router.CanGoBack() || router.CanGoForward() {
		t.Fatalf("从详情页切换栏目后应清空旧栏目的前进与后退记录，实际为 %q", router.Location())
	}
}

func TestDetailScrollCompactsAndExpandsDock(t *testing.T) {
	var compact *ui.Signal[bool]
	var scroll *ui.ScrollState
	tt := ui.NewTester(func() {
		compact = ui.NewSignal(false)
		scroll = ui.NewScrollState()
		page := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
		bindDockScroll(page, func() *ui.ScrollState { return scroll }, compact, func() bool { return dockSection("/collection") == "/" })
		page.Children(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).TrackScroll(scroll).Children(func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(1200), s.Shrink(0))
			})
		})
	}, 400, 600)
	defer checkAndCloseUI(t, tt)

	point := ui.Point{X: 100, Y: 100}
	tt.Scroll(point, 0, 120)
	tt.Advance(300 * time.Millisecond)
	if !compact.Peek() {
		t.Fatal("详情页向下滚动后应融合底栏")
	}
	tt.Scroll(point, 0, -120)
	tt.Advance(300 * time.Millisecond)
	if compact.Peek() {
		t.Fatal("详情页向上滚动后应展开底栏")
	}
	scroll.ScrollTo(0, 300, ui.Smooth)
	tt.Advance(time.Second)
	if scroll.Y() < 299 || compact.Peek() {
		t.Fatal("程序滚动应移动列表且不改变底栏状态")
	}
}

func TestPlayerDismissDragFollowsPageHeightAndSettles(t *testing.T) {
	var player *playerOverlay
	var handle func(ui.PointerEvent)
	tt := ui.NewTester(func() {
		player = newPlayerOverlay()
		page := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
		handle = attachPlayerDismiss(page, &lyricDismissRegion{}, func() bool { return false }, player)
	}, 400, 600)
	defer checkAndCloseUI(t, tt)
	player.open(ui.Rect{}, miniNormal)
	tt.Advance(time.Second)
	gesture := func(kind ui.PointerEventKind, y float32) {
		handle(ui.PointerEvent{Kind: kind, Window: ui.Point{X: 100, Y: y}})
	}
	gesture(ui.PointerPress, 100)
	gesture(ui.PointerMove, 166)
	if progress := player.progress.Peek(); progress < .899 || progress > .901 {
		t.Fatalf("拖动 60 像素应收起整页的十分之一，当前进度为 %f", progress)
	}
	gesture(ui.PointerRelease, 166)
	tt.Advance(playerMotion.Duration)
	if player.progress.Peek() != 1 {
		t.Fatal("未达到阈值的拖动应在 220 毫秒后回到展开状态")
	}
	gesture(ui.PointerPress, 100)
	gesture(ui.PointerMove, 250)
	gesture(ui.PointerRelease, 250)
	tt.Advance(time.Second)
	if player.mounted.Peek() {
		t.Fatal("超过阈值的拖动应收起播放页")
	}
}

func TestPlayerArtworkMovesBetweenMiniBarAndCoverStage(t *testing.T) {
	var player *playerOverlay
	var stage ui.Element
	tt := ui.NewTester(func() {
		player = newPlayerOverlay()
		player.panel = ui.Box().Style(s.Width(400), s.Height(600))
		player.panel.Children(func() {
			stage = ui.Box().Style(s.Position(s.Absolute), s.Left(50), s.Top(100), s.Width(300), s.Height(200))
		})
	}, 400, 600)
	defer checkAndCloseUI(t, tt)
	player.anchor = ui.Rect{X: 18, Y: 520, W: 364, H: 56}
	player.titleHeight = 40
	player.progress.Jump(.5)
	pose := player.artworkPose(stage, 200)
	if pose.X != -84 || pose.Y != -86 || pose.Scale < .599 || pose.Scale > .601 {
		t.Fatalf("封面应位于迷你条与沉浸页封面的中间位置和尺寸，实际为 %+v", pose)
	}
	if offset := player.collapseOffsetY(); offset != 240 {
		t.Fatalf("标题和歌词应跟随面板顶部移动，实际位移为 %f", offset)
	}
}

func TestCurrentSongJumpTracksVisibleDock(t *testing.T) {
	compact := ui.NewSignal(false)
	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			rows := make([]int, 32)
			for i := range rows {
				rows[i] = i
			}
			list := ui.List(rows, func(i int) int { return i }, func(_ int, _ ui.ListRow) {
				ui.Text("歌曲")
			}).RowHeight(songRowHeight).Style(s.Width(s.Fill), s.Height(s.Fill))
			scroll := ui.NewScrollState()
			list.TrackScroll(scroll)
			currentSongJump(list, scroll, func() int { return 25 }, func() float32 {
				return dockVisibleInset(compact.Get(), 24)
			})
		})
	}, 400, 600)
	defer checkAndCloseUI(t, tt)
	const label = "跳转到当前播放"
	tt.Advance(350 * time.Millisecond)
	expanded, found := tt.Find(label)
	if !found || expanded.Y+expanded.H != 600-16-136-24 {
		t.Fatalf("展开时定位按钮应避开底栏和安全区，实际位置为 %+v", expanded)
	}
	compact.Set(true)
	tt.Frame()
	fused, found := tt.Find(label)
	if !found || fused.Y+fused.H != 600-16-64-24 {
		t.Fatalf("融合后定位按钮应贴近迷你条，实际位置为 %+v", fused)
	}
}

func TestSongActionsCloseAfterConfirmedQueueAddition(t *testing.T) {
	track := song{ID: "track", Title: "测试曲目"}
	v := &screen{
		player:       ui.NewSignalFunc(state{}, nil),
		songMenu:     ui.NewSignal(&songActions{track: track}),
		busy:         ui.NewSignal(false),
		commandError: ui.NewSignal(""),
		queueAdded:   make(map[string]song),
		requests:     make(chan command, 1),
	}
	tt := ui.NewTester(func() { v.songActionsSheet(ui.NewRouter("/")) }, 420, 600)
	defer checkAndCloseUI(t, tt)
	tt.Advance(300 * time.Millisecond)
	if err := tt.Click("添加到播放队列"); err != nil {
		t.Fatal(err)
	}
	select {
	case request := <-v.requests:
		if request.path != "/player/queue-add" {
			t.Fatalf("收到意外的播放操作：%s", request.path)
		}
	default:
		t.Fatal("应发送加入播放队列的请求")
	}
	if v.songMenu.Peek() == nil {
		t.Fatal("收到播放队列确认前应保留菜单")
	}
	v.player.Set(state{Queue: []string{track.ID}})
	v.busy.Set(false)
	tt.Frame()
	if v.songMenu.Peek() != nil {
		t.Fatal("确认入队后应收起菜单")
	}
}

func TestRecommendationFeedbackBelongsToItsSongMenu(t *testing.T) {
	track := song{ID: "recommended", Title: "推荐测试曲目"}
	clicks := 0
	v := &screen{
		player:       ui.NewSignalFunc(state{}, nil),
		songMenu:     ui.NewSignal(&songActions{track: track}),
		busy:         ui.NewSignal(false),
		commandError: ui.NewSignal(""),
	}
	tt := ui.NewTester(func() { v.songActionsSheet(ui.NewRouter("/recommendations")) }, 420, 600)
	defer checkAndCloseUI(t, tt)
	tt.Advance(300 * time.Millisecond)
	if tt.HasExactText("无感") {
		t.Fatal("普通歌曲菜单不应显示推荐反馈")
	}
	v.songMenu.Set(&songActions{
		track: track, feedbackBusy: func() bool { return false },
		dismissRecommendation: func() { clicks++ },
	})
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	if err := tt.Click("对这首推荐歌曲不感兴趣"); err != nil {
		t.Fatal(err)
	}
	if clicks != 1 || v.songMenu.Peek() != nil {
		t.Fatal("选择无感应只发送一次反馈并关闭菜单")
	}
}

func TestPlayerDismissRespectsLyricScrollAndBottomControls(t *testing.T) {
	if !canStartPlayerDismiss(120, 600, false) || canStartPlayerDismiss(120, 600, true) ||
		canStartPlayerDismiss(421, 600, false) {
		t.Fatal("歌词未到顶部或从底部控件起手时，不应接管为关闭手势")
	}
	if playerDismissThreshold(400) != 96 || playerDismissThreshold(600) != 108 || playerDismissThreshold(1000) != 160 {
		t.Fatal("关闭距离应随页面高度调整，并限制在 96 到 160 之间")
	}
}

func TestWidePlayerLayoutRequiresLandscapeAndMinimumWidth(t *testing.T) {
	for _, sample := range []struct {
		width, height float32
		wide          bool
	}{{768, 600, true}, {1024, 768, true}, {767, 500, false}, {800, 800, false}, {800, 1000, false}, {900, 0, false}} {
		if got := widePlayerLayout(sample.width, sample.height); got != sample.wide {
			t.Errorf("%g × %g 的宽屏布局状态为 %t，预期 %t", sample.width, sample.height, got, sample.wide)
		}
	}
}

func TestCoverSeekDragDoesNotSwitchToLyrics(t *testing.T) {
	lyrics := ui.NewSignal(false)
	v := &screen{
		player:   ui.NewSignalFunc(state{SongID: "track", DurationMs: 120000}, nil),
		busy:     ui.NewSignal(false),
		requests: make(chan command, 1),
	}
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			playerPager(lyrics, func() {
				v.seekBar("track", func() int64 { return 0 })
			}, func() { ui.Text("歌词页面") }, nil)
		})
	}, 360, 600)
	defer checkAndCloseUI(t, tt)
	bar, ok := tt.Find("播放进度")
	if !ok || bar.Empty() {
		t.Fatal("封面页应显示播放进度条")
	}
	start := ui.Point{X: bar.X + bar.W*.8, Y: bar.Y + bar.H/2}
	end := ui.Point{X: bar.X + bar.W*.15, Y: start.Y}
	tt.FingerDown(start)
	tt.FingerMove(end)
	tt.FingerUp(end)
	if lyrics.Peek() {
		t.Fatal("横向拖动进度条时切到了歌词页")
	}
	select {
	case request := <-v.requests:
		if request.path != "/player/seek" {
			t.Fatalf("拖动进度条发出了错误的操作：%s", request.path)
		}
		position := request.body.(map[string]any)["positionMs"].(int64)
		if position < 1000 {
			t.Fatalf("应提交拖动后的播放位置：%d", position)
		}
		if _, visible := tt.Find(playerClock(position)); !visible {
			t.Fatal("等待播放器确认时，时间应继续显示目标位置")
		}
	default:
		t.Fatal("释放进度条后应提交播放位置")
	}
}

func TestPlayerClockPadsMinutes(t *testing.T) {
	if playerClock(0) != "00:00" || playerClock(75000) != "01:15" || playerClock(6000000) != "100:00" {
		t.Fatal("播放时间应补齐分钟和秒，并保留超过两位的分钟数")
	}
}

func TestMiniPlayerSwipeDirection(t *testing.T) {
	cases := []struct {
		offset, velocity float32
		want             string
	}{
		{-48, 0, "next"},
		{48, 0, "previous"},
		{-47, 0, ""},
		{47, 0, ""},
		{-16, -801, "next"},
		{16, 801, "previous"},
		{-15, -1200, ""},
		{15, 1200, ""},
		{-16, 1200, ""},
	}
	for _, sample := range cases {
		if got := miniPlayerSwipeDirection(sample.offset, sample.velocity); got != sample.want {
			t.Errorf("位移 %g、速度 %g 时得到 %q，预期 %q", sample.offset, sample.velocity, got, sample.want)
		}
	}
}
