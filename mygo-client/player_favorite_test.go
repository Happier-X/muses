package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestPlayerFavoriteSaveAndExternalRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var reads, saves atomic.Int32
		v := &screen{busy: ui.NewSignal(false), favoritesRevision: ui.NewSignal(4)}
		request := func(_ context.Context, _ string, liked *bool) (favoriteState, error) {
			if liked == nil {
				reads.Add(1)
				return favoriteState{}, nil
			}
			if saves.Add(1) == 1 {
				return favoriteState{}, errors.New("保存失败")
			}
			return favoriteState{Liked: *liked}, nil
		}
		tt := ui.NewTester(func() {
			v.playerFavoriteControl("a", func() s.Color { return s.Palette.Text }, request)
		}, 420, 640)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		click := func() {
			t.Helper()
			if err := tt.Click("♡"); err != nil {
				t.Fatal(err)
			}
			flushUI(tt)
		}
		click()
		if saves.Load() != 1 || v.favoritesRevision.Peek() != 4 {
			t.Fatal("失败的保存不应发布刷新")
		}
		click()
		if _, ok := tt.Find("♥"); !ok || reads.Load() != 1 || saves.Load() != 2 || v.favoritesRevision.Peek() != 5 {
			t.Fatalf("保存后应直接显示已喜欢，读取 %d，保存 %d", reads.Load(), saves.Load())
		}
		v.favoritesRevision.Set(6)
		tt.Frame()
		flushUI(tt)
		if _, ok := tt.Find("♡"); !ok || reads.Load() != 2 {
			t.Fatal("其他页面取消收藏后未同步")
		}
	})
}

func TestPlayerFavoriteRefreshDuringSave(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		v := &screen{busy: ui.NewSignal(false), favoritesRevision: ui.NewSignal(0)}
		var reads atomic.Int32
		release := make(chan struct{})
		request := func(ctx context.Context, _ string, liked *bool) (favoriteState, error) {
			if liked == nil {
				reads.Add(1)
				return favoriteState{}, nil
			}
			select {
			case <-ctx.Done():
				return favoriteState{}, ctx.Err()
			case <-release:
				return favoriteState{Liked: true}, nil
			}
		}
		tt := ui.NewTester(func() {
			v.playerFavoriteControl("a", func() s.Color { return s.Palette.Text }, request)
		}, 420, 640)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		if err := tt.Click("♡"); err != nil {
			t.Fatal(err)
		}
		v.favoritesRevision.Set(1)
		tt.Frame()
		flushUI(tt)
		if reads.Load() != 1 {
			t.Fatal("保存期间不应并发刷新")
		}
		close(release)
		flushUI(tt)
		flushUI(tt)
		if _, ok := tt.Find("♡"); !ok || reads.Load() != 2 || v.favoritesRevision.Peek() != 2 {
			t.Fatal("保存完成后未同步其他入口的修改")
		}
	})
}

func TestPlayerFavoriteReadRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		v := &screen{busy: ui.NewSignal(false), favoritesRevision: ui.NewSignal(0)}
		var reads atomic.Int32
		request := func(context.Context, string, *bool) (favoriteState, error) {
			if reads.Add(1) == 1 {
				return favoriteState{}, errors.New("暂时无法读取")
			}
			return favoriteState{Liked: true, Fixed: true}, nil
		}
		tt := ui.NewTester(func() {
			v.playerFavoriteControl("a", func() s.Color { return s.Palette.Text }, request)
		}, 420, 640)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		if err := tt.Click("♡"); err != nil {
			t.Fatal(err)
		}
		flushUI(tt)
		if _, ok := tt.Find("♥"); !ok || reads.Load() != 2 {
			t.Fatalf("重试后未恢复曲库喜欢状态，读取 %d 次", reads.Load())
		}
	})
}

func TestPlayerFavoriteSwitchCancelsSave(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		v := &screen{busy: ui.NewSignal(false), favoritesRevision: ui.NewSignal(0)}
		songID := ui.NewSignal("a")
		cancelled := make(chan struct{})
		request := func(ctx context.Context, id string, liked *bool) (favoriteState, error) {
			if liked == nil {
				return favoriteState{}, nil
			}
			<-ctx.Done()
			close(cancelled)
			return favoriteState{Liked: true}, nil
		}
		tt := ui.NewTester(func() {
			ui.DynamicOn(songID.Get, func(id string) {
				v.playerFavoriteControl(id, func() s.Color { return s.Palette.Text }, request)
			})
		}, 420, 640)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		if err := tt.Click("♡"); err != nil {
			t.Fatal(err)
		}
		flushUI(tt)
		songID.Set("b")
		tt.Frame()
		flushUI(tt)
		select {
		case <-cancelled:
		default:
			t.Fatal("切歌未取消保存")
		}
		if _, ok := tt.Find("♡"); !ok || v.favoritesRevision.Peek() != 0 {
			t.Fatal("旧歌保存结果改变了新歌状态")
		}
	})
}
