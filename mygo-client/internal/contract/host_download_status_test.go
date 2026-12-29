package contract

import "testing"

func TestDownloadStatusLabelsAndActivity(t *testing.T) {
	for _, test := range []struct {
		status DownloadStatus
		label  string
		active bool
	}{
		{"PREPARING", "准备下载", true},
		{"DOWNLOADING", "下载中", true},
		{"METADATA", "保存歌曲信息", true},
		{"SAVING", "保存中", true},
		{"UPLOADING", "上传中", true},
		{"PENDING_UPLOAD", "本地已保存，待上传", false},
		{"WAITING", "待下载", false},
		{"PAUSED", "已暂停", false},
		{"FAILED", "下载失败", false},
		{"COMPLETED", "已完成", false},
		{"UNKNOWN", "", false},
	} {
		if s := test.status; s.Active() != test.active || s.Label() != test.label {
			t.Errorf("状态 %s 显示为 %q，进行中为 %t", s, s.Label(), s.Active())
		}
	}
}
