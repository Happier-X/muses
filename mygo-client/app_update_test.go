package main

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
)

func TestAutoUpdateSettingRetryAndRollback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const status = "已是最新版本"
		session := newAppUpdateSession(t.Context(), appUpdateState{Stage: "idle", Status: status})
		reads := 0
		var writes []bool
		tt := ui.NewTester(func() {
			ui.Column().Children(func() {
				autoUpdateSetting(session, func(context.Context) (appUpdateInfo, error) {
					reads++
					if reads == 1 {
						return appUpdateInfo{}, context.DeadlineExceeded
					}
					return appUpdateInfo{Version: "1.0.0", Tag: "旧版本", AutoUpdate: false}, nil
				}, func(_ context.Context, value bool) (appUpdateInfo, error) {
					writes = append(writes, value)
					if len(writes) == 1 {
						return appUpdateInfo{}, context.DeadlineExceeded
					}
					return appUpdateInfo{AutoUpdate: value}, nil
				})
			})
		}, 420, 300)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		if _, ok := tt.Find("读取自动更新设置失败"); !ok {
			t.Fatal("读取失败时应提示重试")
		}
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			flushUI(tt)
			flushUI(tt)
		}
		click("重试")
		click("自动更新")
		if _, ok := tt.Find("保存自动更新设置失败"); !ok {
			t.Fatal("未显示保存错误")
		}
		if st := session.state.Peek(); st.Info.Version != "1.0.0" || st.Status != status || st.Stage != "idle" {
			t.Fatal("读取设置或保存失败覆盖了检查更新结果", st)
		}
		click("自动更新")
		if len(writes) != 2 || !writes[0] || !writes[1] {
			t.Fatal("首次保存失败后开关未恢复", writes)
		}
		if _, ok := tt.Find("保存自动更新设置失败"); ok {
			t.Fatal("保存成功后仍显示错误")
		}
	})
}

func TestAutoUpdateSettingCancelsOnLeave(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		session := newAppUpdateSession(t.Context(), appUpdateState{Stage: "idle"})
		var visible *ui.Signal[bool]
		var pending context.Context
		release := make(chan struct{})
		tt := ui.NewTester(func() {
			visible = ui.NewSignal(true)
			ui.Show(visible.Get, func() {
				autoUpdateSetting(session, func(ctx context.Context) (appUpdateInfo, error) {
					pending = ctx
					<-release
					return appUpdateInfo{Version: "已过期"}, nil
				}, nil)
			})
		}, 420, 300)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		visible.Set(false)
		tt.Frame()
		if pending == nil || pending.Err() != context.Canceled {
			t.Error("离开设置页面未取消读取")
		}
		close(release)
		flushUI(tt)
		flushUI(tt)
		if session.state.Peek().Info.Version != "" {
			t.Fatal("离开后仍应用了过期版本")
		}
	})
}

func TestAppUpdateDownloadText(t *testing.T) {
	const mb = 1 << 20
	for _, test := range []struct {
		speed int64
		want  string
	}{
		{0, ""},
		{1023, " · 1023 B/s"},
		{1024, " · 1.0 KB/s"},
		{512 * 1024, " · 512.0 KB/s"},
		{mb, " · 1.0 MB/s"},
		{3 * mb / 2, " · 1.5 MB/s"},
		{1 << 30, " · 1.0 GB/s"},
	} {
		st := appUpdateState{Bytes: mb, Total: 2 * mb, Speed: test.speed}
		if got := appUpdateDownloadText(st); got != "正在下载 1.0 MB / 2.0 MB（50%）"+test.want {
			t.Errorf("每秒 %d 字节时显示异常：%s", test.speed, got)
		}
		st.Total = 0
		if got := appUpdateDownloadText(st); got != "正在下载 1.0 MB"+test.want {
			t.Errorf("总大小未知时显示异常：%s", got)
		}
	}
}
