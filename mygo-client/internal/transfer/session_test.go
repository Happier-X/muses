package transfer

import (
	"encoding/json"
	"testing"

	"muses/mygo-client/internal/contract"
)

func TestReportChangesAndFinalProgress(t *testing.T) {
	var j job
	if s := j.report(); s.Next != "poll" || s.Decision.Patch != nil {
		t.Fatal(s)
	}
	total := int64(12)
	j.progress(0, &total, "v1")
	if p := j.report().Decision.Patch; p == nil || p.Phase != "DOWNLOADING" || p.DownloadedBytes == nil || *p.DownloadedBytes != 0 || p.TotalBytes == nil || *p.TotalBytes != 12 || p.ResumeValidator == nil || *p.ResumeValidator != "v1" {
		t.Fatal(p)
	}
	same := total
	j.progress(0, &same, "v1")
	if j.report().Decision.Patch != nil {
		t.Fatal("相同进度不应重复写入")
	}
	j.progress(0, &total, "v2")
	if p := j.report().Decision.Patch; p == nil || p.ResumeValidator == nil || *p.ResumeValidator != "v2" {
		t.Fatal("续传标记变化未保存")
	}
	j.progress(0, nil, "v2")
	if p := j.report().Decision.Patch; p == nil || !p.ClearTotalBytes {
		t.Fatal("总大小变化未保存")
	}
	j.progress(5, nil, "")
	if p := j.report().Decision.Patch; p == nil || !p.ClearResumeValidator || p.DownloadedBytes == nil || *p.DownloadedBytes != 5 {
		t.Fatal(p)
	}
	j.state.Done = true
	if d := j.report().Decision; d.Patch == nil || !d.Done || d.Error != nil {
		t.Fatal(d)
	}
}

func TestUploadPatchSeparatesProgressAndMessage(t *testing.T) {
	j := job{uploading: true}
	j.progress(5, nil, "")
	j.state.Message = "正在上传"
	if p := j.report().Decision.Patch; p == nil || p.Phase != "UPLOADING" || p.TransferredBytes == nil || *p.TransferredBytes != 5 || p.TransferMessage == nil || *p.TransferMessage != "正在上传" {
		t.Fatal(p)
	}
	if j.report().Decision.Patch != nil {
		t.Fatal("重复写入上传状态")
	}
	j.state.Message = ""
	if p := j.report().Decision.Patch; p == nil || p.TransferredBytes != nil || !p.ClearTransferMessage {
		t.Fatal(p)
	}
	j.progress(9, nil, "")
	if p := j.report().Decision.Patch; p == nil || p.TransferMessage != nil || p.ClearTransferMessage || p.DownloadedBytes != nil || p.TransferredBytes == nil || *p.TransferredBytes != 9 {
		t.Fatal(p)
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
