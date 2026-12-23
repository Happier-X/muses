package main

import (
	"encoding/json"
	"testing"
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
