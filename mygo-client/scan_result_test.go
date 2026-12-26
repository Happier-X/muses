package main

import "testing"

func TestSourceScanResultNormalized(t *testing.T) {
	got := (sourceScanResult{Scanned: -2, Added: -1, Missing: -4}).normalized("音乐")
	if got.Scanned != 0 || got.Added != 0 || got.Missing != 0 || got.Message != "音乐 · 未发现支持的音频文件" {
		t.Fatalf("结果归一化错误: %+v", got)
	}
	got = (sourceScanResult{Scanned: 6, Added: 2, Missing: 1}).normalized("本地")
	if got.Message != "本地 · 找到 6 首，新增 2 首，1 首未找到" {
		t.Fatal(got.Message)
	}
	got = (sourceScanResult{Scanned: 8, Skipped: true}).normalized("音源")
	if got.Message != "音源 · 扫描结果异常，已保留原有歌曲" {
		t.Fatal(got.Message)
	}
}

func TestScanProgressNormalized(t *testing.T) {
	if got := (scanProgress{Current: 3}).normalized(); got.Current != 3 || got.Total != 0 {
		t.Fatalf("总数未知时应保留已扫描数量，得到 %+v", got)
	}
	if got := (scanProgress{Current: -1, Total: -2}).normalized(); got != (scanProgress{}) {
		t.Fatal(got)
	}
	if got := (scanProgress{Current: 12, Total: 10, File: "歌.flac"}).normalized(); got.Current != 10 || got.Total != 10 || got.File != "歌.flac" {
		t.Fatal(got)
	}
}

func TestSourceScanCountsAreBounded(t *testing.T) {
	got := (sourceScanResult{Scanned: 4, Added: 9, Missing: 8}).normalized("本地")
	if got.Added != 4 || got.Missing != 4 {
		t.Fatal(got)
	}
}
