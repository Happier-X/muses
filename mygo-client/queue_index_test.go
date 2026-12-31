package main

import (
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestQueueListMovedRows(t *testing.T) {
	keys := queueRowKeys([]string{"甲", "乙", "甲"})
	if keys[0] == keys[2] || queueRowKeys([]string{"丙", "甲", "乙", "甲"})[3] != keys[2] {
		t.Fatal("重复歌曲的行键不唯一或不稳定")
	}
	ids := ui.NewSignalFunc([]string{"甲", "乙", "甲"}, nil)
	current := ui.NewSignal(0)
	v := &screen{busy: ui.NewSignal(false), player: ui.NewSignalFunc(state{}, nil), trackCommandPending: ui.NewSignal(false), requests: make(chan command, 1)}
	tracks := ui.NewSignalFunc(map[string]song{"甲": {ID: "甲", Title: "歌曲甲"}, "乙": {ID: "乙", Title: "歌曲乙"}, "丙": {ID: "丙", Title: "歌曲丙"}}, nil)
	tt := ui.NewTester(func() {
		v.queueList(ids.Get, current.Get, func(id string) song {
			return tracks.Get()[id]
		})
	}, 420, 640)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	first, ok := tt.Find("歌曲甲")
	if !ok {
		t.Fatal("缺少第一首歌曲")
	}
	second := first.Center()
	second.Y += 2 * songRowHeight
	tt.ClickAt(second)
	select {
	case cmd := <-v.requests:
		body := cmd.body.(map[string]any)
		if body["index"] != 2 || body["songId"] != "甲" {
			t.Fatal("未定位到第二次入队的歌曲", cmd)
		}
	default:
		t.Fatal("点击重复歌曲未发送播放请求")
	}
	v.busy.Set(false)
	tt.Frame()
	if err := tt.Focus("歌曲乙"); err != nil {
		t.Fatal(err)
	}
	ids.Set([]string{"丙", "甲", "乙", "甲"})
	current.Set(1)
	tt.Frame()
	if !tt.Focused("歌曲乙") {
		t.Fatal("队首插入后丢失焦点")
	}
	check := func(label, path string, index int) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		select {
		case cmd := <-v.requests:
			body := cmd.body.(map[string]any)
			if cmd.path != path || body["index"] != index || body["songId"] != "乙" {
				t.Fatal("队列操作位置错误", cmd)
			}
		default:
			t.Fatal("未发送队列操作")
		}
		v.busy.Set(false)
		tt.Frame()
	}
	check("歌曲乙", "/player/queue-play", 2)
	ids.Set([]string{"乙", "甲", "甲"})
	current.Set(0)
	tt.Frame()
	check("从队列移除 歌曲乙", "/player/queue-remove", 0)
}

func TestQueueLibraryIndex(t *testing.T) {
	data := &library{Songs: []song{{ID: "a"}, {ID: "b"}, {ID: "a", Title: "更新"}}}
	index := queueLibraryIndex(data, nil)
	if len(index) != 2 || index["a"] != &data.Songs[2] || index["b"] != &data.Songs[1] || index["未知"] != nil {
		t.Fatal("应引用当前曲库快照，重复编号以最后一条为准")
	}
	short := queueLibraryIndex(data, []string{"a", "a", "未知"})
	if len(short) != 2 || short["a"] != &data.Songs[2] || short["b"] != nil || short["未知"] != nil {
		t.Fatal("短队列不应保留无关曲目或覆盖缺失曲目的回退路径")
	}
	if len(queueLibraryIndex(nil, nil)) != 0 {
		t.Fatal("空曲库应返回空索引")
	}
}

func BenchmarkQueueLibraryIndex(b *testing.B) {
	data := &library{Songs: make([]song, 10000)}
	for i := range data.Songs {
		data.Songs[i] = song{ID: strconv.Itoa(i), Title: "曲目", Artist: "歌手", Album: "专辑"}
	}
	for _, size := range []int{50, 10000} {
		b.Run(strconv.Itoa(size), func(b *testing.B) {
			var subset []string
			if size < len(data.Songs) {
				for i := range size {
					subset = append(subset, data.Songs[i].ID)
				}
			}
			for b.Loop() {
				if len(queueLibraryIndex(data, subset)) != size {
					b.Fatal("队列索引缺少曲目")
				}
			}
		})
	}
}
