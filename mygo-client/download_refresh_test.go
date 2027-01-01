package main

import (
	"bytes"
	"errors"
	"reflect"
	"slices"
	"testing"
)

func TestDownloadRowStreaming(t *testing.T) {
	first := `{ "ID":"初始", "id":"甲", "Track":{"id":"曲目"}, "track":{"title":"歌曲"}, "extra":[1, {"x":true}] }`
	second := `{"id":"乙","track":{"id":"二","lyrics":"[00:12]第一句\n第二句"}}`
	raw := []byte(" \n[\t" + first + " \r\n , \t" + second + " ]\n")
	rows, summary, err := downloadRowsWithSummary(raw)
	if err != nil || len(rows) != 2 || len(summary) != 2 || string(rows[0]) != first || string(rows[1]) != second {
		t.Fatal("必须原样保留下载行并去掉行外的空白和分隔符", err)
	}
	if summary[0].Id != "甲" || summary[0].Track.Id != "曲目" || summary[0].Track.Title != "歌曲" {
		t.Fatal("旧版大小写匹配或重复字段合并规则发生变化", summary[0])
	}
	for _, row := range rows {
		if len(row) != cap(row) || &row[0] != &raw[bytes.Index(raw, row)] {
			t.Fatal("行应直接引用原队列，且追加内容不能覆盖下一行")
		}
	}
	for _, tail := range []string{first, `{"track":{"id":"二"}}`, `{"id":"乙","track":{"id":"二"},"target":123}`,
		second[:len(second)-1], `{"id":"乙","track":{"id":"二"},"extra":"` + "\xff" + `"}`} {
		if _, _, _, err := findDownloadRow([]byte("["+first+","+tail+"]"), "甲"); !errors.Is(err, invalidDownloadQueue) {
			t.Fatalf("命中首行后仍应拒绝损坏或重复的后续任务 %q", tail)
		}
	}
}

func TestDownloadFeedReuseWithinGroups(t *testing.T) {
	q := downloadQueue{Tasks: []downloadTask{
		{ID: "完成", Status: "COMPLETED"}, {ID: "等待", Status: "WAITING"},
		{ID: "传输", Active: true, Status: "DOWNLOADING"}, {ID: "暂停", Status: "PAUSED"},
	}, ScrapeUploads: []pendingScrapeUpload{{ID: "补传"}}}
	model := makeDownloadList(q)
	for _, status := range []string{"PENDING_UPLOAD", "FAILED", "PAUSED"} {
		q.Tasks = slices.Clone(q.Tasks)
		q.ScrapeUploads = slices.Clone(q.ScrapeUploads)
		q.Tasks[1].Status = status
		q.Tasks[2].Status = "METADATA"
		q.ScrapeUploads[0].Error = status
		q.ScrapeScheduled = !q.ScrapeScheduled
		q.ScrapeUploading = q.ScrapeUploads[0].ID
		q.MissingFavorites++
		next := model.next(q)
		if &next.rows[0] != &model.rows[0] || !reflect.DeepEqual(next, makeDownloadList(q)) {
			t.Fatal("组内更新应复用已有行并更新统计", status)
		}
		model = next
	}
}
