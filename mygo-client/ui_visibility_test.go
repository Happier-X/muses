package main

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestMarqueePausesWhenHidden(t *testing.T) {
	frames := 0
	tt := ui.NewTester(func() {
		var motion marqueeMotion
		drawMarqueeText("滚动标题应该在恢复窗口后继续显示", 18, 24,
			func() s.Color { return s.Palette.Text }, s.Width(s.Fill), s.Attr{},
			func(p *ui.Painter, width, textWidth float32) (float32, float32) {
				frames++
				return motion.offset(p, width, textWidth)
			}, nil)
	}, 100, 60)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	tt.Advance(1500 * time.Millisecond)
	before := frames
	tt.Advance(100 * time.Millisecond)
	if frames == before {
		t.Fatal("长标题未开始滚动")
	}
	tt.SetWindowHidden(true)
	tt.Frame()
	before = frames
	tt.Advance(500 * time.Millisecond)
	if frames != before {
		t.Errorf("隐藏后仍绘制了 %d 帧", frames-before)
	}
	tt.SetWindowHidden(false)
	tt.Frame()
	before = frames
	tt.Advance(100 * time.Millisecond)
	if frames == before {
		t.Fatal("窗口恢复后滚动未继续")
	}
}

func TestMarqueeResumesWithLatestProgress(t *testing.T) {
	progress := ui.NewSignal(float32(0))
	reads := 0
	var drawn float32
	tt := ui.NewTester(func() {
		drawMarqueeText("这行歌词需要横向滚动才能完整显示", 18, 24,
			func() s.Color { return s.Palette.Text }, s.Width(s.Fill), s.Attr{},
			func(_ *ui.Painter, width, textWidth float32) (float32, float32) {
				drawn = progress.Peek()
				return drawn * (textWidth - width), 0
			}, func() {
				reads++
				progress.Get()
			})
	}, 100, 60)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	tt.SetWindowHidden(true)
	tt.Frame()
	before := reads
	progress.Set(.75)
	tt.Frame()
	if reads != before || drawn != 0 {
		t.Fatal("隐藏时仍跟踪或绘制歌词进度", reads, drawn)
	}
	tt.SetWindowHidden(false)
	tt.Frame()
	if reads <= before || drawn != .75 {
		t.Fatal("恢复后未同步最新歌词进度", reads, drawn)
	}
}

func TestRepeatWhileVisiblePausesWhenHidden(t *testing.T) {
	runs := 0
	tt := ui.NewTester(func() {
		repeatWhileVisible(time.Second, func() {
			runs++
		})
	}, 320, 200)
	defer checkAndCloseUI(t, tt)
	tt.Advance(900 * time.Millisecond)
	if runs != 0 {
		t.Fatalf("计时未到不应执行，实际 %d 次", runs)
	}
	tt.Advance(150 * time.Millisecond)
	if runs != 1 {
		t.Fatalf("可见时每秒应执行一次，实际 %d 次", runs)
	}
	tt.SetWindowHidden(true)
	tt.Frame()
	tt.Advance(5 * time.Second)
	if runs != 1 {
		t.Fatalf("窗口隐藏后不应继续轮询，实际 %d 次", runs)
	}
	tt.SetWindowHidden(false)
	tt.Frame()
	tt.Advance(1001 * time.Millisecond)
	if runs != 2 {
		t.Fatalf("窗口显示后应恢复轮询，实际 %d 次", runs)
	}
}

func TestHiddenReviewProgressUsesCurrentRevision(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var busy *ui.Signal[bool]
		var revision *ui.Signal[int64]
		var pending context.Context
		release := make(chan struct{})
		var calls atomic.Int32
		tt := ui.NewTester(func() {
			busy = ui.NewSignal(false)
			revision = ui.NewSignal[int64](7)
			watchVisibleProgressFor(t.Context(), time.Second, 12*time.Second,
				func() bool { return !busy.Get() }, revision.Peek,
				func(ctx context.Context, rev int64) (int64, error) {
					if calls.Add(1) == 2 {
						pending = ctx
						<-release
					}
					return rev + 1, nil
				}, func(rev int64, _ error) { revision.Set(rev) })
		}, 360, 660)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		tt.Advance(900 * time.Millisecond)
		flushUI(tt)
		if calls.Load() != 1 || revision.Peek() != 8 {
			t.Error("新版本不应触发连续查询")
		}
		tt.Advance(200 * time.Millisecond)
		flushUI(tt)
		busy.Set(true)
		tt.Frame()
		if pending == nil || pending.Err() != context.Canceled {
			t.Error("开始操作时应取消旧进度查询")
		}
		tt.SetWindowHidden(true)
		tt.Frame()
		revision.Set(20)
		busy.Set(false)
		close(release)
		tt.Advance(time.Minute)
		flushUI(tt)
		if revision.Peek() != 20 || calls.Load() != 2 {
			t.Fatal("隐藏时仍在查询或迟到结果覆盖了新状态")
		}
		tt.SetWindowHidden(false)
		tt.Frame()
		flushUI(tt)
		if revision.Peek() != 21 || calls.Load() != 3 {
			t.Fatal("恢复后未使用最新版本读取进度")
		}
	})
}

func TestScrapeProgressYieldsToActions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var state *ui.Signal[*scrapeSnapshot]
		var busy *ui.Signal[bool]
		var calls atomic.Int32
		var pending context.Context
		release := make(chan struct{})
		tt := ui.NewTester(func() {
			state = ui.NewSignal(&scrapeSnapshot{Stage: "queue"})
			busy = ui.NewSignal(false)
			watchScrapeProgress(t.Context(), state, busy, func(ctx context.Context) (scrapeSnapshot, error) {
				if calls.Add(1) == 1 {
					pending = ctx
					<-release
					return scrapeSnapshot{Stage: "matching"}, nil
				}
				return scrapeSnapshot{Stage: "result"}, nil
			}, func(data scrapeSnapshot, err error) { state.Set(&data) })
		}, 420, 600)
		defer checkAndCloseUI(t, tt)
		tt.Advance(time.Minute)
		flushUI(tt)
		if calls.Load() != 0 {
			t.Error("空闲队列不应查询进度")
		}
		state.Set(&scrapeSnapshot{Stage: "matching"})
		tt.Frame()
		flushUI(tt)
		if busy.Peek() || pending == nil {
			t.Error("匹配进度读取期间应允许停止")
		}
		busy.Set(true)
		tt.Frame()
		flushUI(tt)
		if pending == nil || pending.Err() != context.Canceled {
			t.Error("停止操作未取消旧查询")
		}
		state.Set(&scrapeSnapshot{Stage: "preview"})
		busy.Set(false)
		close(release)
		flushUI(tt)
		if state.Peek().Stage != "preview" || calls.Load() != 1 {
			t.Fatal("迟到的匹配结果覆盖了停止后的预览")
		}
		for _, next := range []scrapeSnapshot{{Stage: "writing"}, {Stage: "queue", Undoing: true}} {
			state.Set(&next)
			tt.Frame()
			flushUI(tt)
			if state.Peek().Stage != "result" {
				t.Fatal("写回或撤销未获取最新进度")
			}
		}
		tt.Advance(time.Minute)
		flushUI(tt)
		if calls.Load() != 3 {
			t.Fatal("任务结束后仍在轮询", calls.Load())
		}
	})
}

func TestScrapeHistoryRestore(t *testing.T) {
	busy := ui.NewSignal(true)
	entry := ui.NewSignal(scrapeHistoryEntry{id: "song"})
	synced := 0
	finish := func(restoring bool) {
		finishHistoryRestore(scrapeHistory{Version: 1, Restoring: restoring}, busy, entry, func() { synced++ })
	}
	finish(false)
	finish(false)
	if busy.Peek() || entry.Peek().id != "" || synced != 1 {
		t.Fatal("同步恢复完成后即使版本号不变也应退出预览，仅刷新一次")
	}
	busy.Set(true)
	entry.Set(scrapeHistoryEntry{id: "next"})
	finish(true)
	if !busy.Peek() || entry.Peek().id != "next" || synced != 1 {
		t.Fatal("异步恢复中应保留预览并禁止重复提交")
	}
	finish(false)
	if busy.Peek() || synced != 2 {
		t.Fatal("异步恢复完成后未刷新队列")
	}
}

func TestScrapeHistoryPolling(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		var pending context.Context
		release := make(chan struct{})
		var submitting, fetching *ui.Signal[bool]
		var version int
		tt := ui.NewTester(func() {
			submitting, fetching = ui.NewSignal(false), ui.NewSignal(false)
			watchScrapeHistory(submitting, fetching, func(ctx context.Context) (scrapeHistory, error) {
				n := int(calls.Add(1))
				if n == 1 {
					pending = ctx
					<-release
				}
				return scrapeHistory{Version: n, Restoring: n == 2}, nil
			}, func(data scrapeHistory, err error) {
				version = data.Version
			})
		}, 420, 600)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		tt.SetWindowHidden(true)
		tt.Frame()
		flushUI(tt)
		if pending == nil || pending.Err() != context.Canceled || fetching.Peek() {
			t.Error("隐藏窗口未取消历史读取")
		}
		submitting.Set(true)
		tt.SetWindowHidden(false)
		tt.Frame()
		flushUI(tt)
		if calls.Load() != 1 {
			t.Error("提交恢复时不应读取旧历史")
		}
		submitting.Set(false)
		tt.Frame()
		flushUI(tt)
		close(release)
		flushUI(tt)
		if version != 2 {
			t.Fatal("提交后未刷新或被迟到的结果覆盖", version)
		}
		tt.Advance(time.Second)
		flushUI(tt)
		tt.Advance(time.Minute)
		flushUI(tt)
		if version != 3 || calls.Load() != 3 || fetching.Peek() {
			t.Fatal("恢复完成后应停止查询", version, calls.Load())
		}
	})
}

func TestBuiltinLxSettingPolling(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var reads, writes atomic.Int32
		var pending context.Context
		release := make(chan struct{})
		tt := ui.NewTester(func() {
			builtinLxControl(func(ctx context.Context, enabled *bool) (builtinLxPreferences, error) {
				if enabled != nil {
					writes.Add(1)
					return builtinLxPreferences{Enabled: *enabled}, nil
				}
				switch reads.Add(1) {
				case 1:
					return builtinLxPreferences{}, context.DeadlineExceeded
				case 3:
					pending = ctx
					<-release
				}
				return builtinLxPreferences{Enabled: true, Status: "可用"}, nil
			})
		}, 420, 300)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		tt.Advance(10 * time.Second)
		flushUI(tt)
		if reads.Load() != 1 {
			t.Fatal("初始读取失败后应等待重试", reads.Load())
		}
		if err := tt.Click("重试"); err != nil {
			t.Fatal(err)
		}
		flushUI(tt)
		tt.Advance(5 * time.Second)
		flushUI(tt)
		if err := tt.Click("使用内置 LX 音源"); err != nil {
			t.Error(err)
		}
		flushUI(tt)
		if pending == nil || pending.Err() != context.Canceled || writes.Load() != 1 {
			t.Error("慢查询不应阻塞关闭音源", reads.Load(), writes.Load())
		}
		close(release)
		flushUI(tt)
		tt.Advance(time.Minute)
		flushUI(tt)
		if _, ok := tt.Find("关闭后仅使用自行导入的 LX 音源"); !ok || reads.Load() != 3 {
			t.Fatal("关闭后仍有轮询或旧结果覆盖了选择", reads.Load())
		}
	})
}

func TestWebDAVSyncPlaybackSettings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		v := &screen{
			viewContext: t.Context(), reload: make(chan struct{}, 1),
			preferences:   ui.NewSignalFunc(playbackSettings{Quality: "320k"}, nil),
			settingsError: ui.NewSignal(playbackSettingsFailure{}),
			settingsBusy:  ui.NewSignal(false),
		}
		var calls atomic.Int32
		var first context.Context
		release := make(chan struct{})
		tt := ui.NewTester(func() {
			v.watchSyncedPlaybackSettings(func(ctx context.Context, prefs *playbackSettings) error {
				if calls.Add(1) == 1 {
					first = ctx
					<-release
					prefs.Quality = "旧音质"
				} else {
					prefs.Quality = "flac"
					prefs.Translation = true
				}
				return nil
			})
		}, 420, 300)
		defer checkAndCloseUI(t, tt)
		v.refreshAfterWebDavSync(1)
		tt.Frame()
		flushUI(tt)
		v.settingsBusy.Set(true)
		tt.Frame()
		if first == nil || first.Err() != context.Canceled {
			t.Error("开始保存时应取消旧同步读取")
		}
		v.refreshAfterWebDavSync(2)
		v.refreshAfterWebDavSync(3)
		tt.Frame()
		flushUI(tt)
		if calls.Load() != 1 || v.pendingSettingsSync.Peek() != 3 {
			t.Error("保存期间只应保留最近一次同步")
		}
		v.preferences.Set(playbackSettings{Quality: "flac"})
		v.settingsBusy.Set(false)
		tt.Frame()
		flushUI(tt)
		close(release)
		flushUI(tt)
		if prefs := v.preferences.Peek(); prefs.Quality != "flac" || !prefs.Translation {
			t.Fatal("最新偏好丢失或被旧请求覆盖", prefs)
		}
		v.refreshAfterWebDavSync(3)
		v.refreshAfterWebDavSync(2)
		v.settingsBusy.Set(true)
		tt.Frame()
		v.settingsBusy.Set(false)
		tt.Frame()
		flushUI(tt)
		if calls.Load() != 2 || v.pendingSettingsSync.Peek() != 0 {
			t.Fatal("已应用的同步不应重复读取", calls.Load())
		}
	})
}

func TestWebDAVSyncPolling(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var busy *ui.Signal[bool]
		var calls atomic.Int32
		var pending context.Context
		var updates int
		release := make(chan struct{})
		tt := ui.NewTester(func() {
			busy = ui.NewSignal(false)
			watchVisibleProgress(t.Context(), 2*time.Second, 10*time.Second, busy.Get, func(ctx context.Context) (webdavSyncState, error) {
				switch calls.Add(1) {
				case 1:
					pending = ctx
					<-release
					return webdavSyncState{}, nil
				case 2:
					return webdavSyncState{}, context.DeadlineExceeded
				}
				return webdavSyncState{}, nil
			}, func(data webdavSyncState, err error) {
				updates++
				if err == nil {
					busy.Set(data.Busy)
				}
			})
		}, 420, 600)
		defer checkAndCloseUI(t, tt)
		tt.Advance(time.Minute)
		flushUI(tt)
		if calls.Load() != 0 {
			t.Fatal("空闲时不应查询同步状态")
		}
		busy.Set(true)
		tt.Frame()
		tt.Advance(5 * time.Second)
		flushUI(tt)
		tt.SetWindowHidden(true)
		tt.Frame()
		tt.Advance(time.Minute)
		flushUI(tt)
		if calls.Load() != 1 || pending == nil || pending.Err() != context.Canceled {
			t.Error("慢查询不应重叠，隐藏后应取消查询")
		}
		tt.SetWindowHidden(false)
		tt.Frame()
		flushUI(tt)
		close(release)
		flushUI(tt)
		if calls.Load() != 2 || updates != 1 || !busy.Peek() {
			t.Fatal("恢复后应立即查询并忽略旧结果")
		}
		tt.Advance(2 * time.Second)
		flushUI(tt)
		tt.Advance(time.Minute)
		flushUI(tt)
		if calls.Load() != 3 || updates != 2 || busy.Peek() {
			t.Fatal("查询失败应重试，完成后应停止轮询")
		}
	})
}

func TestDownloadFeedPausesWhileHidden(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		var feed downloadFeed
		tt := ui.NewTester(func() {
			feed = newDownloadFeed(func() bool { return false }, func(context.Context) (downloadQueue, error) {
				calls.Add(1)
				return downloadQueue{Tasks: []downloadTask{{ID: "keep", Title: "任务"}}}, nil
			})
		}, 420, 600)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		if feed.model.Peek() == nil {
			t.Fatal("下载队列更新异常", calls.Load(), feed.loadError.Peek())
		}
		if calls.Load() != 1 {
			t.Fatalf("初始读取次数异常: %d", calls.Load())
		}
		tt.SetWindowHidden(true)
		tt.Frame()
		tt.Advance(20 * time.Second)
		flushUI(tt)
		if calls.Load() != 1 {
			t.Fatalf("窗口隐藏后仍在读取下载队列: %d", calls.Load())
		}
		tt.SetWindowHidden(false)
		tt.Frame()
		flushUI(tt)
		if calls.Load() != 2 {
			t.Fatal("窗口恢复后应立即读取一次队列", calls.Load())
		}
		tt.Advance(12 * time.Second)
		flushUI(tt)
		if calls.Load() != 3 {
			t.Fatal("恢复后应按空闲间隔轮询一次", calls.Load())
		}
	})
}

func TestDownloadFeedStartsHidden(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mounted *ui.Signal[bool]
		var calls atomic.Int32
		tt := ui.NewTester(func() {
			mounted = ui.NewSignal(false)
			ui.DynamicOn(mounted.Get, func(show bool) {
				if show {
					newDownloadFeed(func() bool { return false }, func(context.Context) (downloadQueue, error) {
						calls.Add(1)
						return downloadQueue{}, nil
					})
				}
			})
		}, 420, 600)
		defer checkAndCloseUI(t, tt)
		tt.SetWindowHidden(true)
		mounted.Set(true)
		tt.Frame()
		flushUI(tt)
		if calls.Load() != 0 {
			t.Fatal("隐藏时进入下载页不应读取队列")
		}
		tt.SetWindowHidden(false)
		tt.Frame()
		flushUI(tt)
		if calls.Load() != 1 {
			t.Fatal("首次显示下载页应读取一次队列", calls.Load())
		}
	})
}

func TestDownloadFeedDropsHiddenRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		var feed downloadFeed
		var pending context.Context
		release := make(chan struct{})
		tt := ui.NewTester(func() {
			feed = newDownloadFeed(func() bool { return false }, func(ctx context.Context) (downloadQueue, error) {
				switch calls.Add(1) {
				case 2:
					pending = ctx
					<-release
					return downloadQueue{}, context.Canceled
				case 1:
					return downloadQueue{}, nil
				default:
					return downloadQueue{Tasks: []downloadTask{{ID: "恢复后新增"}}}, nil
				}
			})
		}, 420, 600)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		first := feed.model.Peek()
		feed.refresh()
		flushUI(tt)
		tt.SetWindowHidden(true)
		tt.Frame()
		flushUI(tt)
		if pending == nil || pending.Err() != context.Canceled || feed.refreshing.Peek() {
			t.Error("隐藏后应立即取消在途读取并结束刷新")
		}
		feed.refresh()
		flushUI(tt)
		if first == nil || feed.model.Peek() != first || calls.Load() != 2 || feed.refreshing.Peek() {
			t.Error("隐藏时应保留原队列并忽略刷新")
		}
		tt.SetWindowHidden(false)
		tt.Frame()
		flushUI(tt)
		current := feed.model.Peek()
		close(release)
		flushUI(tt)
		if current == nil || current == first || current.header.total != 1 || feed.model.Peek() != current || feed.loadError.Peek() != "" || calls.Load() != 3 {
			t.Fatal("旧请求干扰了恢复后的下载队列", calls.Load(), feed.loadError.Peek())
		}
		tt.Advance(13 * time.Second)
		flushUI(tt)
		if calls.Load() != 4 || feed.model.Peek() != current {
			t.Fatal("相同内容应继续轮询并保留已显示的队列")
		}
	})
}
