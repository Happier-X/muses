package transfer

import (
	"encoding/json"
	"testing"

	"muses/mygo-client/internal/contract"
)

func TestReportChangesAndFinalProgress(t *testing.T) {
	var j job
	if s := j.report(); s.Next != "poll" || s.Decision.Progress || s.Decision.Notice {
		t.Fatal(s)
	}
	total := int64(12)
	j.progress(0, &total, "v1")
	if !j.report().Decision.Progress {
		t.Fatal("首个进度丢失")
	}
	same := total
	j.progress(0, &same, "v1")
	if j.report().Decision.Progress {
		t.Fatal("相同进度不应重复写入")
	}
	j.progress(0, &total, "v2")
	if !j.report().Decision.Progress {
		t.Fatal("续传标记变化未保存")
	}
	j.progress(0, nil, "v2")
	if !j.report().Decision.Progress {
		t.Fatal("总大小变化未保存")
	}
	j.progress(5, nil, "v2")
	j.state.Message = "正在上传"
	if d := j.report().Decision; !d.Progress || !d.Notice {
		t.Fatal(d)
	}
	if d := j.report().Decision; d.Progress || d.Notice {
		t.Fatal(d)
	}
	j.state.Message = ""
	if d := j.report().Decision; d.Progress || !d.Notice {
		t.Fatal(d)
	}
	j.state.Done = true
	if d := j.report().Decision; !d.Progress || !d.Done || d.Error != nil {
		t.Fatal(d)
	}
}

func TestReportHostContract(t *testing.T) {
	var j job
	j.state.Probe = "quality-1.flac"
	if s := j.report(); s.Next != "quality" || s.Decision.Error != nil {
		t.Fatal(s)
	}
	j.state.Probe = "quality-1/other"
	if j.report().Decision.Error == nil {
		t.Fatal("接受了无效的探测文件")
	}
	j.state = snapshot{Done: true, Error: "不可用", Unavailable: true}
	if d := j.report().Decision; !d.Unavailable || d.Error != nil || d.Done {
		t.Fatal(d)
	}
	j.state = snapshot{Done: true, Error: "超时", uploadState: uploadState{Expired: true}}
	if d := j.report().Decision; !d.Expired || d.Error != nil || d.Done {
		t.Fatal(d)
	}
	var result contract.TransferState
	if err := json.Unmarshal(failure(), &result); err != nil || !result.Done || result.Decision.Error == nil || *result.Decision.Error != result.Error {
		t.Fatal(result, err)
	}
}
