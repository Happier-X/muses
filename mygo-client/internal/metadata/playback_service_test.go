package metadata

import (
	"muses/mygo-client/internal/contract"
	"testing"
)

func TestRestorePlaybackConfig(t *testing.T) {
	for initial := 0; initial < 4; initial++ {
		for current := 0; current < 4; current++ {
			got := RestorePlaybackConfig(initial&1 != 0, initial&2 != 0, current&1 != 0, current&2 != 0)
			if want := 3 &^ (initial ^ current); got != want {
				t.Errorf("初始 %02b，当前 %02b，可恢复项 %02b，预期 %02b", initial, current, got, want)
			}
		}
	}
}

func TestNotificationSessionPoll(t *testing.T) {
	// 无曲目、其他歌曲、空文档、已采用的文档都不应读取 JNI 字节数组。
	for _, tc := range []struct {
		song, same, lines, applied bool
		want                       int
	}{
		{false, true, true, false, 1},
		{true, false, true, false, 3},
		{true, true, false, false, 3},
		{true, true, true, true, 3},
	} {
		state := NotificationState{Changed: true, HasSong: tc.song, Installed: true, SameSong: tc.same, HasLines: tc.lines, Applied: tc.applied}
		if got := NotificationSessionPoll(1, 0, state, nil); got != tc.want {
			t.Errorf("切歌 %v，标志 %d", tc, got)
		}
	}

	playingOnline.call(object{"cmd": "clear"})
	t.Cleanup(func() { playingOnline.call(object{"cmd": "clear"}) })
	state := NotificationState{HasSong: true, SameSong: true, HasLines: true}
	poll := func() int {
		return NotificationSessionPoll(2000, 0, state, func() string { return "歌曲" })
	}
	if got := poll(); got != 2 {
		t.Fatalf("本地歌曲应只重读，得到 %d", got)
	}
	playingOnline.call(object{"cmd": "remember", "songs": []contract.Song{{Id: "歌曲", SourceType: contract.SourceTypeOnline}}})
	if got := poll(); got != 6 {
		t.Fatalf("同一歌曲登记后应重读并采用新文档，得到 %d", got)
	}
	state.Requested = true
	if got := poll(); got != 14 {
		t.Fatalf("已请求在线歌词仍应重读曲库并采用页面文档，得到 %d", got)
	}
	state.Requested = false
	playingOnline.call(object{"cmd": "clear"})
	if got := poll(); got != 2 {
		t.Fatalf("会话清空后仍采用了在线文档，得到 %d", got)
	}
}

func TestNotificationRetryAfterOnlineRequest(t *testing.T) {
	state := NotificationState{HasSong: true, Requested: true}
	if got := NotificationSessionPoll(2099, 100, state, nil); got != 0 {
		t.Fatalf("提前重读，得到 %d", got)
	}
	if got := NotificationSessionPoll(2100, 100, state, nil); got != 2|8 {
		t.Fatalf("同曲重试应只重读曲库，得到 %d", got)
	}
	state.Installed = true
	if got := NotificationSessionPoll(2100, 100, state, nil); got != 0 {
		t.Fatalf("已有歌词仍在重读，得到 %d", got)
	}
	state.Changed = true
	if got := NotificationSessionPoll(2100, 100, state, nil); got != 1|2 {
		t.Fatalf("上一曲任务阻止新曲在线查询，得到 %d", got)
	}
}
