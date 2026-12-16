package main

import (
	"context"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/mp3"
)

type nativeTrack struct {
	player *audio.Player
	ended  atomic.Bool
}

type fallbackState struct {
	state
	Ended bool
}

// 播放队列和后端切换由界面的播放协程统一处理。
type windowsPlayback struct {
	original []string
	queue    []string
	current  state
	native   *nativeTrack
	fallback bool
	ended    bool
}

func newPlayback() *windowsPlayback {
	audio.SetLatency(audio.LatencyPlayback)
	return &windowsPlayback{current: state{RepeatMode: "all"}}
}

func (p *windowsPlayback) close() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = p.stop(ctx)
}

func (p *windowsPlayback) stop(ctx context.Context) error {
	if p.fallback {
		var result fallbackState
		if err := call(ctx, "/player/fallback-stop", struct{}{}, &result); err != nil {
			return err
		}
		p.fallback = false
	}
	if p.native != nil {
		p.native.player.Close()
		p.native = nil
	}
	p.ended = false
	return nil
}

func (p *windowsPlayback) reorder() {
	p.queue = slices.Clone(p.original)
	if p.current.ShuffleEnabled {
		rand.Shuffle(len(p.queue), func(i, j int) {
			p.queue[i], p.queue[j] = p.queue[j], p.queue[i]
		})
	}
}

func (p *windowsPlayback) load(ctx context.Context, id string, paused bool) {
	p.current = state{
		SongID:         id,
		ShuffleEnabled: p.current.ShuffleEnabled,
		RepeatMode:     p.current.RepeatMode,
	}
	args := map[string]string{"songId": id}
	var item struct {
		Song      *song
		LocalPath string
	}
	if err := call(ctx, "/library/playback-item", args, &item); err != nil {
		p.current.PlaybackError = err.Error()
		return
	}
	p.current.Song = item.Song
	if item.Song != nil {
		p.current.DurationMs = item.Song.DurationMs
	}
	switch strings.ToLower(filepath.Ext(item.LocalPath)) {
	case ".wav", ".mp3":
		if file, err := os.Open(item.LocalPath); err == nil {
			if player, err := audio.OpenStream(file); err == nil {
				track := &nativeTrack{player: player}
				p.native = track
				player.OnEnd(func() { track.ended.Store(true) })
				if !paused {
					player.Play()
				}
				p.sampleNative()
				return
			} else {
				file.Close()
			}
		}
	}

	p.loadFallback(ctx, paused)
}

func (p *windowsPlayback) loadFallback(ctx context.Context, paused bool) {
	p.fallback = true
	p.current.IsPlaying = false
	p.current.PositionMs = 0
	args := map[string]any{"songId": p.current.SongID, "paused": paused}
	if err := p.fallbackRequest(ctx, "/player/fallback-play", args); err != nil {
		p.current.PlaybackError = err.Error()
	}
}

func (p *windowsPlayback) fallbackRequest(ctx context.Context, path string, body any) error {
	var result fallbackState
	if err := call(ctx, path, body, &result); err != nil {
		return err
	}
	if result.SongID != p.current.SongID {
		p.fallback = false
		p.current.IsPlaying = false
		p.current.PlaybackError = "播放服务已重启，请重新播放"
		return nil
	}
	p.current.IsPlaying = result.IsPlaying
	p.current.PositionMs = result.PositionMs
	p.current.DurationMs = result.DurationMs
	p.current.PlaybackError = result.PlaybackError
	p.ended = result.Ended
	return nil
}

func (p *windowsPlayback) sampleNative() {
	track := p.native
	p.ended = track.ended.Load()
	p.current.IsPlaying = track.player.Playing()
	p.current.PositionMs = track.player.Position().Milliseconds()
	if duration := track.player.Duration().Milliseconds(); duration > 0 {
		p.current.DurationMs = duration
	}
	if p.ended {
		p.current.PositionMs = p.current.DurationMs
	}
}

func (p *windowsPlayback) switchTo(ctx context.Context, id string, paused bool) error {
	if err := p.stop(ctx); err != nil {
		return err
	}
	p.load(ctx, id, paused)
	return nil
}

func (p *windowsPlayback) request(ctx context.Context, cmd command, out *state) error {
	index := slices.Index(p.queue, p.current.SongID)
	switch cmd.path {
	case "/player/play":
		var scope struct{ Queue []string }
		if err := call(ctx, "/library/playback-queue", cmd.body, &scope); err != nil {
			return err
		}
		id := cmd.body.(map[string]string)["songId"]
		if !slices.Contains(scope.Queue, id) {
			return errors.New("曲目已不在当前列表")
		}
		if err := p.switchTo(ctx, id, false); err != nil {
			return err
		}
		p.original = scope.Queue
		p.reorder()
	case "/player/next", "/player/previous":
		if index >= 0 {
			step := 1
			if cmd.path == "/player/previous" {
				step = len(p.queue) - 1
			}
			if err := p.switchTo(ctx, p.queue[(index+step)%len(p.queue)], false); err != nil {
				return err
			}
		}
	case "/player/queue-play", "/player/queue-remove":
		args := cmd.body.(map[string]any)
		id, target := args["songId"].(string), args["index"].(int)
		if target < 0 || target >= len(p.queue) || p.queue[target] != id {
			return errors.New("播放队列已变化，请重新选择")
		}
		if cmd.path == "/player/queue-play" {
			if err := p.switchTo(ctx, id, false); err != nil {
				return err
			}
		} else if err := p.remove(ctx, target, id); err != nil {
			return err
		}
	case "/player/queue-clear":
		if !slices.Equal(p.queue, cmd.body.(map[string][]string)["expected"]) {
			return errors.New("播放队列已变化，请重新确认")
		}
		if err := p.stop(ctx); err != nil {
			return err
		}
		p.original, p.queue = nil, nil
		p.clearCurrent()
	case "/player/shuffle":
		enabled := cmd.body.(map[string]bool)["enabled"]
		if enabled != p.current.ShuffleEnabled {
			p.current.ShuffleEnabled = enabled
			p.reorder()
		}
	case "/player/repeat":
		p.current.RepeatMode = cmd.body.(map[string]string)["mode"]
	case "/player/toggle":
		if err := p.toggle(ctx); err != nil {
			return err
		}
	case "/player/seek":
		if err := p.seek(ctx, cmd); err != nil {
			return err
		}
	case "/player/state":
		if p.fallback {
			if err := p.fallbackRequest(ctx, cmd.path, nil); err != nil {
				return err
			}
		}
		if p.native != nil {
			p.sampleNative()
			if audio.Err() != nil && (p.current.IsPlaying || p.ended) {
				p.native.player.Close()
				p.native = nil
				p.ended = false
				p.loadFallback(ctx, false)
			}
		}
		if p.ended && index >= 0 {
			if p.current.RepeatMode != "one" {
				index = (index + 1) % len(p.queue)
			}
			if err := p.switchTo(ctx, p.queue[index], false); err != nil {
				return err
			}
		}
	default:
		return errors.New("不支持的播放操作")
	}
	if p.native != nil {
		p.sampleNative()
	}
	*out = p.current
	out.Queue = slices.Clone(p.queue)
	if index := slices.Index(p.queue, p.current.SongID); index >= 0 {
		out.QueueIndex = &index
	}
	return nil
}

func (p *windowsPlayback) clearCurrent() {
	p.current = state{ShuffleEnabled: p.current.ShuffleEnabled, RepeatMode: p.current.RepeatMode}
}

func (p *windowsPlayback) remove(ctx context.Context, index int, id string) error {
	current := id == p.current.SongID
	paused := !p.current.IsPlaying && !p.ended && p.current.PlaybackError == ""
	if current {
		if err := p.stop(ctx); err != nil {
			return err
		}
	}
	p.queue = slices.Delete(p.queue, index, index+1)
	p.original = slices.DeleteFunc(p.original, func(songID string) bool { return songID == id })
	if current {
		if len(p.queue) == 0 {
			p.clearCurrent()
		} else {
			p.load(ctx, p.queue[index%len(p.queue)], paused)
		}
	}
	return nil
}

func (p *windowsPlayback) toggle(ctx context.Context) error {
	if p.native != nil {
		if p.native.ended.Load() {
			return p.switchTo(ctx, p.current.SongID, false)
		}
		if p.native.player.Playing() {
			p.native.player.Pause()
		} else {
			p.native.player.Play()
		}
		return nil
	}
	if p.fallback {
		return p.fallbackRequest(ctx, "/player/toggle", struct{}{})
	}
	if p.current.SongID != "" {
		return p.switchTo(ctx, p.current.SongID, false)
	}
	return nil
}

func (p *windowsPlayback) seek(ctx context.Context, cmd command) error {
	args := cmd.body.(map[string]any)
	if id, _ := args["songId"].(string); id != "" && p.current.SongID != id {
		return errors.New("歌曲已切换，请重新调整进度")
	}
	if p.native == nil {
		if p.fallback {
			return p.fallbackRequest(ctx, cmd.path, cmd.body)
		}
		return errors.New("当前歌曲尚未就绪")
	}
	target := max(0, args["positionMs"].(int64))
	if p.current.DurationMs > 0 {
		target = min(target, p.current.DurationMs)
	}
	p.native.player.Seek(time.Duration(target) * time.Millisecond)
	return nil
}
