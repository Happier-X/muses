package main

import (
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
)

// 仅在 synctest.Test 内使用。等待后台任务交付结果，再由界面线程处理 Post。
func flushUI(tt *ui.Tester) {
	synctest.Wait()
	tt.Frame()
}

func checkAndCloseUI(t *testing.T, tt *ui.Tester) {
	t.Helper()
	defer tt.Close()
	for _, location := range tt.Untracked() {
		t.Errorf("在响应式绑定外读取了信号：%s", location)
	}
	for _, location := range tt.OwnedWrites() {
		t.Errorf("在组件构建或计算绑定时写入了信号：%s", location)
	}
	for _, location := range tt.StoreWrites() {
		t.Errorf("在 Update 外修改了界面存储：%s", location)
	}
	for _, location := range tt.StaticEffects() {
		t.Errorf("副作用没有订阅任何信号：%s", location)
	}
}
