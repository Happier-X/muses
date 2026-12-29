package main

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestDownloadPreferencesCancelOnLeave(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var visible *ui.Signal[bool]
		var pending context.Context
		release := make(chan struct{})
		initial := downloadPreferences{Quality: "320k", Qualities: []downloadOption{{Key: "flac", Label: "无损"}}}
		tt := ui.NewTester(func() {
			visible = ui.NewSignal(true)
			ui.Show(visible.Get, func() {
				downloadPreferencesEditor(initial, func(ctx context.Context, _ downloadPreferences, action, value string) (downloadPreferences, error) {
					if action != "quality" || value != "flac" {
						t.Error("下载品质参数不正确")
					}
					pending = ctx
					<-release
					return downloadPreferences{}, errors.New("已过期")
				}, nil)
			})
		}, 420, 640)
		defer checkAndCloseUI(t, tt)
		if err := tt.Click("下载品质"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		if err := tt.Click("无损"); err != nil {
			t.Fatal(err)
		}
		flushUI(tt)
		visible.Set(false)
		tt.Frame()
		if pending == nil || pending.Err() != context.Canceled {
			t.Error("离开页面未取消保存请求")
		}
		close(release)
		visible.Set(true)
		flushUI(tt)
		if _, ok := tt.Find("已过期"); ok {
			t.Fatal("旧请求的错误出现在新页面")
		}
	})
}

func TestDownloadPreferencesReloadWithoutResaving(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		initial := downloadPreferences{Directory: "旧目录"}
		var writes, reads int
		tt := ui.NewTester(func() {
			ui.Column().Children(func() {
				downloadPreferencesEditor(initial, func(_ context.Context, current downloadPreferences, action, _ string) (downloadPreferences, error) {
					writes++
					if action != "pickDirectory" || current.Directory != initial.Directory {
						t.Error("目录选择参数不正确")
					}
					if writes == 1 {
						return downloadPreferences{}, errors.New("目录不可用")
					}
					return downloadPreferences{}, errors.Join(errDownloadPreferencesRefresh, context.DeadlineExceeded)
				}, func(context.Context, string) (downloadPreferences, error) {
					reads++
					if reads == 1 {
						return downloadPreferences{}, context.DeadlineExceeded
					}
					return downloadPreferences{Directory: "新目录"}, nil
				})
			})
		}, 420, 640)
		defer checkAndCloseUI(t, tt)
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			flushUI(tt)
			tt.Advance(time.Second)
		}
		click("设备下载目录")
		click("选择目录")
		if _, ok := tt.Find("目录不可用"); !ok {
			t.Fatal("未提示保存错误")
		}
		click("设备下载目录")
		click("选择目录")
		click("重新读取下载设置")
		click("重新读取下载设置")
		if _, ok := tt.Find("新目录"); !ok || writes != 2 || reads != 2 {
			t.Fatal("重试应只读取最新设置，不应重新选择目录", writes, reads)
		}
		if _, ok := tt.Find("重新读取下载设置"); ok {
			t.Fatal("成功后仍显示重新读取按钮")
		}
	})
}
