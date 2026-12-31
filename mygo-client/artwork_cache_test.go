package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
)

func BenchmarkPlaybackArtwork(b *testing.B) {
	for _, alpha := range []bool{false, true} {
		name := "opaque"
		if alpha {
			name = "alpha"
		}
		b.Run(name, func(b *testing.B) {
			img := image.NewNRGBA(image.Rect(0, 0, 256, 256))
			for i := 0; i < len(img.Pix); i += 4 {
				img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(i/4), byte(i/1024), 120, 255
				if alpha {
					img.Pix[i+3] = byte(i / 4)
				}
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, img); err != nil {
				b.Fatal(err)
			}
			for b.Loop() {
				art, err := decodeArtwork(b.Context(), "song", buf.Bytes(), true)
				if err != nil || art.bitmap == nil || art.flow == nil {
					b.Fatal("播放封面解码失败", err)
				}
			}
		})
	}
}

func testArtworkBitmap(t *testing.T, red uint8) trackArtwork {
	t.Helper()
	bitmap, err := ui.DecodeBitmapScaled(testThumbnailPNG(t, red), 384)
	if err != nil {
		t.Fatal(err)
	}
	return trackArtwork{bitmap: bitmap}
}

func TestArtworkCacheDecodeForPlayback(t *testing.T) {
	data := testThumbnailPNG(t, 230)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if art, err := decodeArtwork(ctx, "a", data, true); !errors.Is(err, context.Canceled) || art.bitmap != nil || art.flow != nil {
		t.Fatal("已取消的请求不应解码封面")
	}
	list, err := decodeArtwork(t.Context(), "a", data, false)
	if err != nil || list.bitmap == nil || list.flow != nil || list.tint.IsSet() {
		t.Fatal("列表只需生成缩略图")
	}
	art, err := decodeArtwork(t.Context(), "a", data, true)
	if err != nil || art.bitmap == nil || art.flow == nil || !art.tint.IsSet() {
		t.Fatal("播放页应同时生成缩略图、强调色和流动背景")
	}
	if w, h := art.bitmap.Size(); w != 384 || h != 192 {
		t.Fatalf("封面缩放尺寸异常 %d×%d", w, h)
	}
	if art.flow.width != 192 || art.flow.height != 96 || len(art.flow.pixels) != 192*96 {
		t.Fatal("流动背景未保留原图比例")
	}
	for _, light := range art.lights {
		if light.R != 230 || light.G != 95 || light.B != 0 {
			t.Fatal("背景分区取色与原图不一致", light)
		}
	}
}

func TestArtworkCacheCollectionFirstFrame(t *testing.T) {
	id := t.Name()
	artworkMemoryCache.remember(id, testArtworkBitmap(t, 230), false)
	defer artworkMemoryCache.invalidate(id)
	current := ui.NewSignal("")
	tt := ui.NewTester(func() {
		ui.DynamicOn(current.Get, func(key string) { coverTile(key, 48, 8, "占位") })
	}, 48, 48)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	if _, ok := tt.Find("占位"); !ok {
		t.Fatal("空封面应显示占位文字")
	}
	current.Set(id)
	tt.Frame()
	if pixel := tt.Image().RGBAAt(24, 24); pixel.R < 225 || pixel.G > 100 || pixel.B > 5 {
		t.Fatalf("列表行首次绘制应直接显示缓存封面，中心像素为 %+v", pixel)
	}
	tt.Advance(250 * time.Millisecond)
	if pixel := tt.Image().RGBAAt(24, 24); pixel.R < 225 || pixel.G > 100 || pixel.B > 5 {
		t.Fatal("缓存封面不应被占位图替换")
	}
}

func TestArtworkCachePlayingSwitch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := &artworkCache{}
		old, updated := testArtworkBitmap(t, 80), testArtworkBitmap(t, 120)
		cache.remember("a", old, true)
		p := state{SongID: "a"}
		v := &screen{player: ui.NewSignalFunc(p, nil)}
		var shown trackArtwork
		var pending int
		suspended := ui.NewSignal(false)
		var requests atomic.Int32
		canceled := make(chan struct{})
		tt := ui.NewTester(func() {
			art := v.observePlayingArtwork(cache, func(ctx context.Context, id string, color bool) (trackArtwork, error) {
				requests.Add(1)
				if id == "slow" {
					<-ctx.Done()
					close(canceled)
					return old, nil
				}
				if id == "missing" {
					return trackArtwork{}, errors.New("无封面")
				}
				return updated, nil
			}, suspended.Get)
			ui.Watch(func() trackArtwork { return art(v.player.Get().SongID) }, func(next, _ trackArtwork) {
				shown = next
				if next.pending {
					pending++
				}
			})
		}, 320, 200)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		if shown.bitmap != old.bitmap || pending != 0 {
			t.Fatal("命中缓存时不应出现占位图")
		}
		change := func(id string) {
			p.SongID = id
			v.player.Set(p)
			tt.Frame()
			flushUI(tt)
		}
		change("slow")
		if !shown.pending || shown.bitmap != nil {
			t.Fatal("加载中不应沿用上一首封面")
		}
		before := pending
		change("a")
		select {
		case <-canceled:
		default:
			t.Fatal("切歌后未取消旧请求")
		}
		if shown.bitmap != old.bitmap || pending != before {
			t.Fatal("切回已缓存曲目时闪过占位图")
		}
		p.TagsRevision++
		change("a")
		if shown.bitmap != updated.bitmap || shown.pending {
			t.Fatal("标签更新后未替换旧封面")
		}
		suspended.Set(true)
		cache.clear()
		count := requests.Load()
		change("skipped")
		change("latest")
		if shown != (trackArtwork{}) || requests.Load() != count {
			t.Fatal("后台仍保留旧背景或请求了新封面")
		}
		suspended.Set(false)
		flushUI(tt)
		if shown.id != "latest" || shown.bitmap != updated.bitmap || requests.Load() != count+1 {
			t.Fatal("前台恢复时应只加载最新歌曲的封面")
		}
		change("missing")
		if shown.bitmap != nil || shown.pending || shown.id != "missing" {
			t.Fatal("加载失败后应退出等待状态")
		}
		change("")
		if shown != (trackArtwork{}) {
			t.Fatal("清空播放队列后应清除封面")
		}
	})
}

func TestArtworkClearDuringLoad(t *testing.T) {
	var cache artworkCache
	art := testArtworkBitmap(t, 100)
	cache.remember("old", art, false)
	finish := make(chan struct{})
	call, err := cache.join(t.Context(), "pending", false, func(context.Context, string, bool) (trackArtwork, error) {
		<-finish
		return art, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	cache.clear()
	close(finish)
	<-call.done
	if len(cache.entries) != 0 || len(cache.recent) != 0 || call.artwork.bitmap != art.bitmap {
		t.Fatal("清理后旧请求只能返回给原调用者，不能重新占用缓存")
	}
	cache.remember("new", art, false)
	if _, ok := cache.lookup("new", false); !ok {
		t.Fatal("清理后无法重新缓存")
	}
}

func TestArtworkCacheCoalescesAndReuses(t *testing.T) {
	cache := &artworkCache{ttl: time.Minute}
	art := testArtworkBitmap(t, 100)
	var calls atomic.Int32
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	fetch := func(ctx context.Context, id string, _ bool) (trackArtwork, error) {
		calls.Add(1)
		started <- struct{}{}
		select {
		case <-release:
			return trackArtwork{id: id, bitmap: art.bitmap}, nil
		case <-ctx.Done():
			return trackArtwork{id: id}, ctx.Err()
		}
	}
	go func() {
		<-started
		time.Sleep(20 * time.Millisecond)
		close(release)
	}()
	const count = 6
	results := make([]trackArtwork, count)
	errs := make([]error, count)
	var wg sync.WaitGroup
	for i := range count {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = cache.load(context.Background(), "song", false, fetch)
		}(i)
	}
	wg.Wait()
	for i, result := range results {
		if errs[i] != nil || result.bitmap != art.bitmap || result.pending {
			t.Fatalf("第 %d 个请求未复用封面: %v", i, errs[i])
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("并发请求应合并为一次，实际 %d 次", calls.Load())
	}
	if hit, ok := cache.lookup("song", false); !ok || hit.bitmap != art.bitmap {
		t.Fatal("完成后未保留可用缓存")
	}
}

func TestArtworkCacheColorUpgrade(t *testing.T) {
	cache := &artworkCache{ttl: time.Minute}
	art := testArtworkBitmap(t, 130)
	var calls atomic.Int32
	fetch := func(_ context.Context, id string, color bool) (trackArtwork, error) {
		calls.Add(1)
		cover := trackArtwork{id: id, bitmap: art.bitmap}
		if color {
			cover.flow = &flowCover{width: 1, height: 1, pixels: []uint32{0}}
		}
		return cover, nil
	}
	plain, err := cache.load(context.Background(), "song", false, fetch)
	if err != nil || plain.flow != nil || calls.Load() != 1 {
		t.Fatal("普通列表请求不应计算取色")
	}
	colored, err := cache.load(context.Background(), "song", true, fetch)
	if err != nil || colored.flow == nil || calls.Load() != 2 {
		t.Fatal("播放页请求应补充取色并缓存")
	}
	reused, err := cache.load(context.Background(), "song", false, fetch)
	if err != nil || reused.bitmap != art.bitmap || reused.flow == nil || calls.Load() != 2 {
		t.Fatal("已取色封面应同时供列表复用")
	}
}

func TestArtworkCacheWaitsForColoredRequest(t *testing.T) {
	cache := &artworkCache{ttl: time.Minute}
	art := testArtworkBitmap(t, 140)
	var calls atomic.Int32
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	fetch := func(ctx context.Context, id string, color bool) (trackArtwork, error) {
		if calls.Add(1) == 1 {
			started <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return trackArtwork{id: id}, ctx.Err()
			}
		}
		cover := trackArtwork{id: id, bitmap: art.bitmap}
		if color {
			cover.flow = &flowCover{width: 1, height: 1, pixels: []uint32{0}}
		}
		return cover, nil
	}
	plainDone := make(chan trackArtwork, 1)
	go func() {
		cover, _ := cache.load(context.Background(), "song", false, fetch)
		plainDone <- cover
	}()
	<-started
	coloredDone := make(chan trackArtwork, 1)
	go func() {
		cover, _ := cache.load(context.Background(), "song", true, fetch)
		coloredDone <- cover
	}()
	close(release)
	if plain := <-plainDone; plain.bitmap != art.bitmap {
		t.Fatal("普通请求未取得缩略图")
	}
	if colored := <-coloredDone; colored.bitmap != art.bitmap || colored.flow == nil {
		t.Fatal("等待中的取色请求未升级")
	}
	if calls.Load() != 2 {
		t.Fatalf("应合并普通加载并升级一次取色，实际 %d 次", calls.Load())
	}
}

func TestArtworkCacheFailuresAndInvalidation(t *testing.T) {
	cache := &artworkCache{ttl: time.Minute}
	art := testArtworkBitmap(t, 150)
	var calls atomic.Int32
	fetch := func(_ context.Context, id string, _ bool) (trackArtwork, error) {
		if calls.Add(1) == 1 {
			return trackArtwork{id: id}, errors.New("读取失败")
		}
		return trackArtwork{id: id, bitmap: art.bitmap}, nil
	}
	if _, err := cache.load(context.Background(), "song", false, fetch); err == nil {
		t.Fatal("失败结果应返回错误")
	}
	if hit, err := cache.load(context.Background(), "song", false, fetch); err != nil || hit.bitmap != art.bitmap {
		t.Fatal("失败结果不应缓存，重试应成功")
	}
	if calls.Load() != 2 {
		t.Fatalf("失败后应重新加载，实际 %d 次", calls.Load())
	}
	cache.invalidate("song")
	if _, ok := cache.lookup("song", false); ok {
		t.Fatal("失效后不应继续命中旧封面")
	}
	if _, err := cache.load(context.Background(), "song", false, fetch); err != nil || calls.Load() != 3 {
		t.Fatal("失效后应重新加载")
	}
}

func TestPlaybackCoverRetention(t *testing.T) {
	var cache artworkCache
	art := testArtworkBitmap(t, 77)
	cache.remember("列表", art, false)
	for _, id := range []string{"一", "二", "三", "四", "五", "六"} {
		cache.remember(id, art, true)
	}
	cache.lookup("一", true)
	cache.remember("七", art, true)
	if _, ok := cache.lookup("二", true); ok || len(cache.entries) != maxPlaybackCovers+1 {
		t.Fatal("没有按最近使用顺序淘汰播放封面")
	}
	for _, id := range []string{"一", "七", "列表"} {
		if _, ok := cache.lookup(id, id != "列表"); !ok {
			t.Fatal("误删封面", id)
		}
	}
}

func TestArtworkCacheEvictsByLimitAndTTL(t *testing.T) {
	cache := &artworkCache{maxEntries: 2}
	art := testArtworkBitmap(t, 80)
	cache.remember("a", art, false)
	cache.remember("b", art, false)
	if _, ok := cache.lookup("a", false); !ok {
		t.Fatal("最近使用的封面被错误淘汰")
	}
	cache.remember("c", art, false)
	if _, ok := cache.lookup("b", false); ok {
		t.Fatal("超过条目上限时未淘汰最旧封面")
	}
	if _, ok := cache.lookup("a", false); !ok {
		t.Fatal("刚使用的封面不应被淘汰")
	}
	bytesCache := &artworkCache{maxEntries: 10, maxBytes: artworkMemory(art) * 2}
	bytesCache.remember("a", art, false)
	bytesCache.remember("b", art, false)
	bytesCache.remember("c", art, false)
	if _, ok := bytesCache.lookup("a", false); ok {
		t.Fatal("超过容量上限时未淘汰最旧封面")
	}
	now := time.Unix(1000, 0)
	ttlCache := &artworkCache{ttl: time.Minute, now: func() time.Time { return now }}
	ttlCache.remember("a", art, false)
	if _, ok := ttlCache.lookup("a", false); !ok {
		t.Fatal("未过期封面应命中")
	}
	now = now.Add(time.Minute + time.Second)
	ttlCache.remember("b", art, false)
	ttlCache.mu.Lock()
	_, retained := ttlCache.entries["a"]
	ttlCache.mu.Unlock()
	if retained {
		t.Fatal("写入新封面前应清理过期项")
	}
	now = now.Add(time.Minute + time.Second)
	if _, ok := ttlCache.lookup("b", false); ok {
		t.Fatal("过期封面应失效")
	}
}

func TestArtworkCacheCancellationDoesNotBreakSharedLoad(t *testing.T) {
	cache := &artworkCache{ttl: time.Minute}
	art := testArtworkBitmap(t, 60)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var calls atomic.Int32
	fetch := func(_ context.Context, id string, _ bool) (trackArtwork, error) {
		calls.Add(1)
		started <- struct{}{}
		<-release
		return trackArtwork{id: id, bitmap: art.bitmap}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	firstDone := make(chan error, 1)
	go func() {
		_, err := cache.load(ctx, "song", false, fetch)
		firstDone <- err
	}()
	<-started
	secondDone := make(chan error, 1)
	go func() {
		cover, err := cache.load(context.Background(), "song", false, fetch)
		if err == nil && cover.bitmap == nil {
			err = errors.New("缺少封面")
		}
		secondDone <- err
	}()
	deadline := time.Now().Add(time.Second)
	for {
		cache.mu.Lock()
		waiters := 0
		if call := cache.inflight["song"]; call != nil {
			waiters = call.waiters
		}
		cache.mu.Unlock()
		if waiters >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("第二个请求未加入共享加载")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-firstDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("取消的等待者应返回取消错误: %v", err)
	}
	close(release)
	if err := <-secondDone; err != nil {
		t.Fatalf("剩余等待者不应被取消影响: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("共享加载被重复执行: %d", calls.Load())
	}
}
