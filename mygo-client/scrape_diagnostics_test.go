package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSourceDiagnostics(t *testing.T) {
	var report singleReviewDiagnostics
	err := json.Unmarshal([]byte(`{"running":true,"rows":[
 {"dimension":"TEXT","status":"OK","candidateCount":3,"elapsedMs":100},
 {"dimension":"COVER","status":"FAILED","imageChecked":true,"failure":"请求失败","httpStatus":404,"elapsedMs":50},
 {"dimension":"LYRICS"}]}`), &report)
	if err != nil || len(report.Rows) != 3 {
		t.Fatal(report, err)
	}
	for i, want := range []string{"歌曲信息 成功，3 个候选 · 100 毫秒", "封面 图片检查失败：请求失败（HTTP 404） · 50 毫秒", "歌词 等待结果"} {
		row := report.Rows[i]
		if got := row.dimensionLabel() + " " + row.summary(report.Running); got != want {
			t.Errorf("诊断显示 %q，期望 %q", got, want)
		}
	}
	if got := report.Rows[2].summary(false); got != "未执行" {
		t.Fatal(got)
	}
}

func TestDiagnosticsUpdateKeepsScrollAndEditor(t *testing.T) {
	data := &singleReviewState{Stage: "review", Diagnostics: singleReviewDiagnostics{Query: "测试", Running: true}}
	for i := range 500 {
		data.Diagnostics.Rows = append(data.Diagnostics.Rows, diagnosticRow{Source: fmt.Sprintf("来源%d", i), Dimension: "TEXT"})
	}
	state := ui.NewSignal(data)
	var action string
	page := singleReviewUI{keywords: [3]*ui.Signal[string]{ui.NewSignal("测试"), ui.NewSignal(""), ui.NewSignal("")}}
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			singleReviewDiagnosticsContent(state, page, func() bool { return false }, func(a string, _ map[string]any) { action = a })
		})
	}, 420, 760)
	defer checkAndCloseUI(t, tt)
	if err := tt.Click("停止诊断"); err != nil || action != "stopDiagnostics" {
		t.Fatal("停止诊断按钮不可用", action, err)
	}
	anchor, ok := tt.Find("来源0 · 歌曲信息")
	if !ok || len(tt.Texts()) > 100 {
		t.Fatal("诊断列表未按需构建", ok, len(tt.Texts()))
	}
	tt.Scroll(ui.Point{X: anchor.X + 5, Y: anchor.Y + 5}, 0, 1200)
	tt.Advance(time.Second)
	if _, ok := tt.Find("来源0 · 歌曲信息"); ok {
		t.Fatal("滚动后第一项应已移出列表")
	}
	next := *data
	next.Diagnostics.Running = false
	next.Diagnostics.Rows = slices.Clone(data.Diagnostics.Rows)
	next.Diagnostics.Completed = len(next.Diagnostics.Rows)
	for i := range next.Diagnostics.Rows {
		next.Diagnostics.Rows[i].Status = "NO_MATCH"
	}
	next.Revision++
	if !sameReviewEditor(data, &next) {
		t.Fatal("仅诊断报告变化时不应重建编辑器")
	}
	state.Set(&next)
	tt.Frame()
	if _, ok := tt.Find("来源0 · 歌曲信息"); ok || !slices.Contains(tt.Texts(), "未找到候选 · 0 毫秒") {
		t.Fatal("结果更新后滚动位置丢失或报告未更新", tt.Texts())
	}
	if err := tt.Click("开始诊断"); err != nil || action != "diagnose" {
		t.Fatal("开始诊断按钮不可用", action, err)
	}
	empty := next
	empty.Diagnostics = singleReviewDiagnostics{}
	empty.ResolvedTitle = "新标题"
	if sameReviewEditor(&next, &empty) {
		t.Fatal("歌曲信息变化时应更新编辑器")
	}
	state.Set(&empty)
	tt.Frame()
	if slices.Contains(tt.Texts(), "未找到候选 · 0 毫秒") {
		t.Fatal("报告清空后不应显示旧结果")
	}
}

func TestHiddenReviewFinishesPendingActions(t *testing.T) {
	page := singleReviewUI{dialog: ui.NewSignal(&singleReviewDialog{kind: "diagnostics"})}
	data := ui.NewSignal(&singleReviewState{Stage: "review", Diagnostics: singleReviewDiagnostics{Running: true}})
	save, busy, matched := ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(false)
	var actions []string
	tt := ui.NewTester(func() {
		hidden := ui.Current().WindowHidden()
		watchReviewAction(func() string {
			if busy.Get() {
				return ""
			}
			return page.nextAction(data.Get(), save.Get(), true, matched.Get(), hidden.Get())
		}, func(action string) {
			actions = append(actions, action)
			busy.Set(true)
		})
	}, 360, 660)
	defer checkAndCloseUI(t, tt)
	advance := func() {
		tt.Frame()
		tt.Advance(2 * time.Second)
	}
	tt.SetWindowHidden(true)
	advance()
	if len(actions) != 0 {
		t.Fatal("隐藏时不应读取诊断进度", actions)
	}
	save.Set(true)
	advance()
	save.Set(false)
	page.dialog.Set(nil)
	busy.Set(false)
	advance()
	data.Set(&singleReviewState{Stage: "review", AI: singleReviewAI{Running: true}})
	matched.Set(true)
	busy.Set(false)
	advance()
	if !slices.Equal(actions, []string{"saveKeywords", "stopDiagnostics", "finishAi"}) {
		t.Fatal("隐藏后漏掉待提交操作", actions)
	}
	matched.Set(false)
	busy.Set(false)
	tt.SetWindowHidden(false)
	advance()
	if len(actions) != 4 || actions[3] != "poll" {
		t.Fatal("窗口恢复后应继续读取进度", actions)
	}
}
