package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func checkAndCloseUI(t *testing.T, tt *ui.Tester) {
	t.Helper()
	defer tt.Close()
	for _, location := range tt.Untracked() {
		t.Errorf("在响应式绑定外读取了信号：%s", location)
	}
	for _, location := range tt.StaticEffects() {
		t.Errorf("副作用没有订阅任何信号：%s", location)
	}
}
