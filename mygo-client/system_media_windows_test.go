package main

import "testing"

func TestSystemMediaPlaybackStatusUsesTrackMetadata(t *testing.T) {
	track := &song{ID: "a"}
	for _, sample := range []struct {
		name    string
		current state
		want    uintptr
	}{
		{"初始无曲目", state{}, 2},
		{"只有曲目编号", state{SongID: "a"}, 2},
		{"同一曲目取得元数据", state{SongID: "a", Song: track}, 4},
		{"正常播放", state{SongID: "a", Song: track, IsPlaying: true}, 3},
	} {
		t.Run(sample.name, func(t *testing.T) {
			if got := systemMediaPlaybackStatus(sample.current); got != sample.want {
				t.Fatalf("系统媒体播放状态为 %d，预期 %d", got, sample.want)
			}
		})
	}
}
