package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"muses/mygo-client/internal/contract"
)

func TestPlaybackOnlineSongsForHost(t *testing.T) {
	track := savedOnlineSong{
		ID: "online:wy:甲", SourceID: "脚本", Path: "muslx://wy/e30?src=source&q=flac",
		Title: "最新引用", Artist: "歌手", Album: "专辑", CoverURI: "封面", DurationMS: 12345,
	}
	old := track
	old.Title = "旧引用"
	other := savedOnlineSong{ID: "乙", SourceID: "另一音源", Title: "无附加信息", Path: "muslx://tx/e30"}
	q := playbackQueue{
		Queue:  []string{track.ID, "本地", other.ID, track.ID},
		Online: []savedOnlineSong{old, other, track, {Path: track.Path}},
	}
	data, err := json.Marshal(q.onlineByID())
	if err != nil {
		t.Fatal(err)
	}
	var songs map[string]contract.Song
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&songs); err != nil {
		t.Fatal(err)
	}
	want := map[string]contract.Song{
		track.ID: {Id: track.ID, SourceId: track.SourceID, Path: track.Path, Title: track.Title,
			SourceType: contract.SourceTypeOnline, Artist: &track.Artist, Album: &track.Album,
			CoverUri: &track.CoverURI, DurationMs: 12345, DurationSec: 12},
		other.ID: {Id: other.ID, SourceId: other.SourceID, Path: other.Path, Title: other.Title, SourceType: contract.SourceTypeOnline},
	}
	if !reflect.DeepEqual(songs, want) {
		t.Fatalf("宿主收到的在线曲目不一致：%s", data)
	}
	if !slices.Equal(q.Queue, []string{track.ID, "本地", other.ID, track.ID}) {
		t.Fatalf("在线引用去重改变了队列：%v", q.Queue)
	}
}
