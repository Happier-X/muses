package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"muses/mygo-client/internal/preferences"
)

func recFixture(name, artist string) recommendedTrack {
	return recommendedTrack{catalogSong{Platform: "wy", SongID: name + artist, Name: name, Artist: artist, MusicInfoJSON: "{}"}, suggestion{name, artist, "测试理由"}}
}
func TestRecommendationLegacySnapshot(t *testing.T) {
	raw := `{"day":"2020-01-01","algorithmVersion":2,"suggested":1,"unmatched":[],"tracks":[{"suggestion":{"name":"旧歌","artist":"甲","reason":"熟悉"},"platform":"wy","songId":"123","name":"旧歌","artist":"甲","album":null,"durationMs":3200,"coverUrl":null,"musicInfoJson":"{\"id\":123}"}]}`
	pool, err := decodePool(raw)
	if err != nil || len(pool.Tracks) != 1 {
		t.Fatal(err, pool)
	}
	rows, reasons := pool.list(nil)
	if reasons["online:wy:123"] != "熟悉" || *rows[0].DurationMS != 3200 || rows[0].MusicInfoJSON != `{"id":123}` {
		t.Fatal(rows, reasons)
	}
	pool.respond("另一首", "乙", true)
	pool.respond("第三首", "丙", false)
	encoded, err := pool.encode()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := decodePool(encoded)
	if err != nil || !reflect.DeepEqual(restored.Tracks, pool.Tracks) || !reflect.DeepEqual(pool.Feedback, restored.Feedback) {
		t.Fatal(err, restored)
	}
	old, err := decodePool(strings.Replace(raw, "Version\":2", "Version\":1", 1))
	if err != nil || len(old.Tracks) != 0 {
		t.Fatal(old, err)
	}
	for _, invalid := range []string{"bad", "{}", `{"version":3,"snapshot":"{}"}`} {
		if _, err := decodePool(invalid); err == nil {
			t.Fatal("不能覆盖损坏或新版本记录")
		}
	}
}
func TestRecommendationParsing(t *testing.T) {
	content := strings.Repeat("\x60", 3) + "json\n" + `[{"name":"甲","artist":"歌手","reason":"相近"},{"name":"甲（现场）","artist":"歌手"},{"song":"乙"},{"title":"丙","singer":"新人"},"丁 - 乐队","戊",{},null,1]` + "\n" + strings.Repeat("\x60", 3)
	want := []suggestion{{"甲", "歌手", "相近"}, {"乙", "", ""}, {"丙", "新人", ""}, {"丁", "乐队", ""}, {"戊", "", ""}}
	if got := parseSuggestions(content); !slices.Equal(got, want) {
		t.Fatal(got)
	}
	if recName("Don't Stop (Live) [重制]") != "dontstop" || recName("歌（新版）") != "歌" {
		t.Fatal("作品归一化失败")
	}
	for _, bad := range []string{"", "抱歉", "[]", "[1,null,{},true]"} {
		if len(parseSuggestions(bad)) != 0 {
			t.Fatal(bad)
		}
	}
}
func TestRecommendationPoolFeedback(t *testing.T) {
	p := makeRecProfile(nil)
	var pool recommendationPool
	for i := 1; i < 20; i++ {
		pool.Tracks = append(pool.Tracks, recFixture(fmt.Sprint(i), "甲"))
	}
	pool.merge(recommendationSnapshot{Tracks: []recommendedTrack{recFixture("1", "甲"), recFixture("20", "甲"), recFixture("21", "甲")}}, p)
	if len(pool.Tracks) != 20 || pool.Tracks[19].Name != "20" {
		t.Fatal(pool)
	}
	pool.respond("1", "甲", false)
	other := recFixture("1", "甲")
	other.Platform = "tx"
	pool.merge(recommendationSnapshot{Tracks: []recommendedTrack{other, recFixture("1", "乙")}}, p)
	if len(pool.Tracks) != 20 || pool.Tracks[19].Artist != "乙" || pool.Tracks[0].Name != "2" {
		t.Fatal(pool)
	}
	var completed recDownload
	completed.Status = "COMPLETED"
	completed.Track.Title = "1"
	completed.Track.Artist = "甲"
	p.owned.add(recID("2", "甲"))
	pool.update(recommendationSnapshot{}, p, []recDownload{completed})
	if len(pool.Tracks) != 19 || len(pool.Feedback) != 1 || !pool.Feedback[0].Liked {
		t.Fatal(pool)
	}
	tuned := p.withPool(pool)
	if tuned.weights["甲"] != 3 || !tuned.excludes(recID("1", "甲")) || tuned.samples[0] != "1 - 甲" || p.weights["甲"] != 0 || p.excludes(recID("1", "甲")) {
		t.Fatal(tuned)
	}
	index := newFavoriteIndex()
	index.add(pool.Tracks[0].displaySong())
	preview, _ := pool.list(&index)
	if len(preview) != 3 || preview[0].Name != pool.Tracks[1].Name {
		t.Fatal(preview)
	}
}
func TestRecommendationLibrary(t *testing.T) {
	lib := map[string]recLibrarySong{"a": {title: "01. 甲 - 作品", source: "LOCAL"}, "b": {title: "新歌 — 乙", source: "WEBDAV"}, "c": {title: "另一个", artist: "丙", source: "ONLINE"}, "d": {title: "普通", artist: "丁", source: "LOCAL"}}
	p := makeRecProfile(lib)
	for _, id := range []recIdentity{recID("作品", "甲"), recID("新歌", "乙"), recID("普通", "丁 / 其他")} {
		if !p.excludes(id) {
			t.Error(id)
		}
	}
	if p.excludes(recID("普通", "乙")) || p.excludes(recID("另一个", "丙")) {
		t.Fatal(p)
	}
}
func TestRecommendationTaste(t *testing.T) {
	const now int64 = 1800000000000
	play := func(id, title, subtitle string, days int) recPlay {
		return recPlay{SongID: id, Title: title, Subtitle: subtitle, PlayedAt: json.Number(fmt.Sprint(now - int64(days)*86400000))}
	}
	recent := play("a", "秘密曲目", "", 0)
	recent.OnlineTrack = &struct{ Artist string }{"甲"}
	entries := []recPlay{recent, play("b", "秘密曲目", "甲 - 专辑", 91), play("c", "其他", "专辑", 2), play("d", "匿名", "群星 - 专辑", 0), play("e", "未来", "甲 - 专辑", -1)}
	profile := makeRecProfile(nil)
	profile.listen(nil, entries, map[string]recCount{"a": {count: 300}, "b": {count: 80}}, now)
	other := makeRecProfile(nil)
	other.listen(nil, entries[:1], map[string]recCount{"a": {count: 25}}, now)
	if !reflect.DeepEqual(profile.weights, other.weights) || len(profile.weights) != 1 || profile.weights["甲"] <= 0 {
		t.Fatal(profile, other)
	}
	if !profile.excludes(recID("秘密曲目", "甲")) || profile.excludes(recID("秘密曲目", "乙")) || profile.excludes(recID("未来", "甲")) {
		t.Fatal(profile.recent)
	}
	if strings.Contains(profile.prompt(20), "秘密曲目") {
		t.Fatal("行为数据不应进入提示词")
	}
	stats := recStats(preferences.Snapshot{"play_stats": `{"songs":{"abc":{"title":"曲目","playCount":2}}}`, "sync_remote_play_stats": `{"phone":{"songs":{"abc":{"title":"曲目","playCount":4}}}}`})
	if stats["abc"].count != 6 {
		t.Fatal(stats)
	}
}
func TestRecommendationBalance(t *testing.T) {
	p := makeRecProfile(nil)
	var tracks []recommendedTrack
	for i := range 60 {
		artist := fmt.Sprintf("歌手%d", i/5)
		if i < 40 {
			p.known[artist] = true
		}
		tracks = append(tracks, recFixture(fmt.Sprint(i), artist))
	}
	p.weights["歌手7"] = 10
	p.recent.add(recID("35", "歌手7"))
	list := p.balance(tracks, 20)
	if len(list) != 20 || list[0].Name != "36" {
		t.Fatal(list)
	}
	counts := map[string]int{}
	known := 0
	for _, item := range list {
		counts[item.Artist]++
		if counts[item.Artist] > 3 {
			t.Fatal("同一歌手过多")
		}
		if p.known[item.Artist] {
			known++
		}
	}
	if known != 14 || len(p.balance(tracks[:5], 20)) != 3 || len(p.balance(tracks[:40], 20)) != 20 {
		t.Fatal(known)
	}
}
func TestRecommendationMatch(t *testing.T) {
	platforms := []string{"tx", "wy", "kg"}
	item := suggestion{Name: "测试歌", Artist: "演唱者"}
	var calls atomic.Int32
	lookup := func(_ context.Context, platform, term string) ([]catalogSong, error) {
		calls.Add(1)
		if term != "测试歌 演唱者" {
			t.Error(term)
		}
		if platform == "kg" {
			return nil, errors.New("不可用")
		}
		track := recFixture(item.Name, item.Artist).catalogSong
		track.Platform = platform
		return []catalogSong{recFixture("测试歌 (Live)", "演唱者").catalogSong, recFixture("测试歌", "同名歌手").catalogSong, track}, nil
	}
	match, ok := matchRecommendation(t.Context(), lookup, platforms, item)
	if !ok || calls.Load() != 1 || match.Name != "测试歌" || match.Artist != "演唱者" {
		t.Fatal(match, calls.Load())
	}
	fallback := func(ctx context.Context, p, k string) ([]catalogSong, error) {
		if p == "wy" {
			return nil, context.DeadlineExceeded
		}
		return lookup(ctx, p, k)
	}
	batch, err := matchBatch(t.Context(), fallback, platforms, []suggestion{item, item})
	if err != nil || len(batch.Tracks) != 1 || batch.Tracks[0].Platform != "tx" || batch.Suggested != 2 {
		t.Fatal(batch, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := matchBatch(ctx, lookup, platforms, []suggestion{item}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
func TestRecommendationHangingProvider(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err := matchBatch(ctx, func(ctx context.Context, _, _ string) ([]catalogSong, error) { <-ctx.Done(); return nil, ctx.Err() }, []string{"wy"}, []suggestion{{Name: "歌曲"}})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
