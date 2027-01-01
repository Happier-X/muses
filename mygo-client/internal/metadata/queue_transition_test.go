package metadata

import (
	"reflect"
	"strconv"
	"testing"

	"muses/mygo-client/internal/contract"
)

func transitionRows(n int) []contract.QueueRow {
	rows := make([]contract.QueueRow, n)
	for i := range rows {
		id := strconv.Itoa(i)
		rows[i] = contract.QueueRow{Id: id, Status: "PAUSED", Track: contract.TrackKey{Id: "song" + id, Title: "歌曲" + id}}
	}
	return rows
}

func TestQueueTransitionMatchesHost(t *testing.T) {
	statuses := []contract.DownloadStatus{"WAITING", "PREPARING", "DOWNLOADING", "METADATA", "SAVING", "UPLOADING", "PENDING_UPLOAD", "PAUSED", "FAILED", "COMPLETED"}
	rows := transitionRows(len(statuses) * 4)
	webdav, quality := "WEBDAV", "flac"
	ids := []string{}
	expected := map[string]string{}
	for i := range rows {
		r := &rows[i]
		r.Status = statuses[i%len(statuses)]
		r.Local = i/len(statuses)%2 == 1
		if i >= 2*len(statuses) {
			r.Kind = &webdav
		}
		ids = append(ids, r.Id)
		if i%3 == 0 {
			expected[r.Id] = string(r.Status)
		} else if i%3 == 1 {
			expected[r.Id] = "旧状态"
		}
	}
	target := &contract.DownloadTarget{Kind: "DEVICE", Directory: "音乐"}
	requests := []contract.QueueTransition{
		{Cmd: "start", Ids: ids, Target: target}, {Cmd: "start", Ids: ids, Expected: &expected},
		{Cmd: "pause"}, {Cmd: "recover"}, {Cmd: "configure"}, {Cmd: "start"},
	}
	for i := range rows {
		id := rows[i].Id
		requests = append(requests, contract.QueueTransition{Cmd: "pause", Id: &id},
			contract.QueueTransition{Cmd: "configure", Id: &id, Quality: &quality, Target: target},
			contract.QueueTransition{Cmd: "configure", Id: &id, Ids: ids})
	}
	for _, req := range requests {
		m := as[object](req)
		m["queue"] = as[[]any](rows)
		want := as[contract.QueueChanges](planQueueEdit(m))
		if got := PlanQueueTransition(req, rows); !reflect.DeepEqual(got, want) {
			t.Fatalf("文件和宿主调度不一致 %v，得到 %v，预期 %v", req, got, want)
		}
	}
}

func TestQueueFavoritesOriginalPositions(t *testing.T) {
	rows := transitionRows(1)
	artist := "歌手"
	rows[0].Track.Artist = &artist
	saved := []contract.FavoriteSelection{{}, {Liked: true, Track: contract.DownloadTrack{Id: "new", Title: "歌曲0", Artist: &artist}}}
	plan := contract.FavoriteBatch{Queue: []string{"0"}, Selected: []string{"new"}, Add: []string{"new"}, Resume: map[string]string{"0": "PAUSED"}}
	got := PlanQueueFavorites(plan, rows, saved, nil)
	if got == nil || len(got.Add) != 1 || got.Add[0].Source != 1 || got.Add[0].Quality != "320k" || got.Accepted["0"] != "PAUSED" || got.Accepted[got.Add[0].Id] != "WAITING" {
		t.Fatal(got)
	}
	if len(plan.Resume) != 1 {
		t.Fatal("修改了调用方的恢复计划")
	}
	rows[0].Status = "FAILED"
	if PlanQueueFavorites(plan, rows, saved, nil) != nil {
		t.Fatal("接受了过期任务")
	}
}

func BenchmarkFileQueuePlan(b *testing.B) {
	rows := transitionRows(2000)
	for _, cmd := range []string{"pause", "recover", "start"} {
		req := contract.QueueTransition{Cmd: cmd}
		if cmd == "pause" {
			req.Id = &rows[999].Id
		}
		if cmd == "start" {
			for _, row := range rows {
				req.Ids = append(req.Ids, row.Id)
			}
		}
		b.Run(cmd, func(b *testing.B) {
			for b.Loop() {
				if PlanQueueTransition(req, rows).Accepted == nil {
					b.Fatal("结果为空")
				}
			}
		})
	}
	b.Run("收藏", func(b *testing.B) {
		var plan contract.FavoriteBatch
		saved := make([]contract.FavoriteSelection, len(rows))
		for i, row := range rows {
			plan.Queue = append(plan.Queue, row.Id)
			saved[i].Liked = i%2 == 0
			saved[i].Track.Id = row.Track.Id
			if saved[i].Liked {
				plan.Selected = append(plan.Selected, row.Track.Id)
			}
		}
		for b.Loop() {
			if got := PlanQueueFavorites(plan, rows, saved, nil); got == nil || len(got.Keep) != len(rows) {
				b.Fatal("收藏计划错误")
			}
		}
	})
}
