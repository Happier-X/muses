package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
)

func TestCollectionFeedLibraryChangesAndRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		songs := ui.NewSignal(&library{})
		var reads, canceled atomic.Int32
		var feed collectionFeed[song]
		load := func(ctx context.Context) ([]song, error) {
			switch reads.Add(1) {
			case 1:
				return []song{{ID: "1", Title: "原歌名"}}, nil
			case 2:
				<-ctx.Done()
				canceled.Add(1)
				return []song{{ID: "1", Title: "过期结果"}}, nil
			case 3:
				return nil, errors.New("读取失败")
			case 4:
				return []song{{ID: "1", Title: "更新歌名"}}, nil
			default:
				return nil, nil
			}
		}
		tt := ui.NewTester(func() {
			feed = collectionData(songs, load)
			feed.showError()
		}, 420, 640)
		defer checkAndCloseUI(t, tt)
		check := func(title string) {
			t.Helper()
			tt.Frame()
			flushUI(tt)
			if data := feed.items.Peek(); len(data) != 1 || data[0].Title != title {
				t.Fatalf("期待 %s，实际 %v", title, data)
			}
		}
		check("原歌名")
		songs.Set(&library{})
		check("原歌名")
		songs.Set(&library{})
		check("原歌名")
		if canceled.Load() != 1 || feed.status.Peek() != "读取失败" {
			t.Fatal("旧查询未取消或错误未显示")
		}
		if err := tt.Click("重试"); err != nil {
			t.Fatal(err)
		}
		check("更新歌名")
		if feed.status.Peek() != "" || feed.refreshing.Peek() {
			t.Fatal("重试后未清除失败和刷新状态")
		}
		feed.refresh()
		feed.refresh()
		flushUI(tt)
		if reads.Load() != 5 || len(feed.items.Peek()) != 0 || feed.loading.Peek() {
			t.Fatal("重复刷新未合并或空列表未更新")
		}
	})
}
