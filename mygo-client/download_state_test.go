package main

import (
	"muses/mygo-client/internal/preferences"
	"testing"
)

func TestDownloadStateTargets(t *testing.T) {
	d, err := newDownloadState(preferences.Snapshot{"download_target_v1": `{"kind":"WEBDAV","sourceId":"w","directory":"/B","label":"旧目录"}`})
	if err != nil {
		t.Fatal(err)
	}
	if p := d.settings(); p.Target != "" || p.TargetLabel != "旧目录（音源已删除）" || p.Quality != "320k" || len(p.Qualities) != 9 {
		t.Fatal(p)
	}
	d.addSource("l", "本地", "LOCAL", `C:\Music`)
	d.addSource("w", "网盘", "WEBDAV", webDavPathsPrefix+`["/A","/B"]`)
	d.addSource("r", "根目录", "WEBDAV", "")
	p := d.settings()
	if d.scrapeSource("w") != "网盘" || d.scrapeSource("l") != "原 WebDAV 音源不可用" || d.scrapeSource("missing") != "原 WebDAV 音源不可用" {
		t.Fatal("待补传音源识别错误")
	}
	if p.Target != "WEBDAV:w:/B" || p.TargetLabel != "网盘 · /B" || len(p.Targets) != 5 || p.Targets[1].Key != `LOCAL:l:C:\Music` || p.Targets[4].Key != "WEBDAV:r:/" {
		t.Fatal(p)
	}
	d.target.Directory = "/old"
	if p = d.settings(); p.Target != "" || p.TargetLabel != "旧目录" {
		t.Fatal(p)
	}
}

func TestDownloadStateQueue(t *testing.T) {
	d, err := newDownloadState(preferences.Snapshot{"download_queue_v1": `[
 {"id":"1","track":{"id":"s","title":"歌曲","coverUri":"https://example.com/art"}},
 {"id":"2","track":{"coverUri":"file:///art"},"target":{"kind":"WEBDAV","sourceId":"w","directory":"/Music","label":"网盘"},"status":"FAILED","failureStage":"UPLOADING","downloadedBytes":50,"totalBytes":100,"transferredBytes":20,"transferTotalBytes":40,"warnings":["歌词","歌词","音质"],"qualityWarning":"音质","localAudioPath":"file","requestedQuality":"flac"},
 {"id":"3","status":"COMPLETED","target":{}},
 {"id":"4","status":"DOWNLOADING","downloadedBytes":50,"totalBytes":100}
 ]`})
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := d.tasks([]string{"1", "3"}, false)
	if err != nil || len(tasks) != 4 {
		t.Fatal(tasks, err)
	}
	if x := tasks[0]; !x.Active || x.Status != "WAITING" || x.Quality != "320k" || x.CoverID != "download:1" || x.TargetKey != "" || x.TargetLabel != "设备下载目录" || x.SongID != "s" {
		t.Fatal(x)
	}
	if x := tasks[1]; x.Active || x.StatusDetail != "上传失败" || x.Bytes != 20 || x.TotalBytes != 40 || x.Warnings != "歌词" || !x.TargetUnavailable || x.CoverID != "" || !x.HasLocalAudio || x.RequestedQuality != "无损" {
		t.Fatal(x)
	}
	if x := tasks[2]; x.Active || x.TargetKey != "DEVICE::" {
		t.Fatal(x)
	}
	if x := tasks[3]; !x.Active || x.Bytes != 50 || x.TotalBytes != 100 {
		t.Fatal(x)
	}
	d.prefs["download_queue_v1"] = "["
	if _, err := d.tasks(nil, false); err == nil {
		t.Fatal("损坏的队列被当作空队列")
	}
}
