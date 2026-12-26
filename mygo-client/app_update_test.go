package main

import "testing"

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
