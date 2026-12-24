package main

import (
	"context"
	"errors"
	"log"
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
	stream         *davStream
	player         *audio.Player
	decoder        *decodedTrack
	ended          atomic.Bool
	started        bool
	recorded       bool
	retryRecord    time.Time
	tagsScanned    bool
	heard          bool
	listenPosition time.Duration
	sourceType     string
	tagResult      chan *song
	cancelTags     context.CancelFunc
}

// 播放协程统一管理队列和 MyGo 播放器。
type windowsPlayback struct {
	original        []string
	queue           []string
	current         state
	native          *nativeTrack
	ended           bool
	historyRevision int64
	pendingListen   time.Duration
	onOpening       func()
	sessionRead     bool
	savedSession    playbackSession
	lastSessionSave time.Time
	attemptedSongs  map[string]bool
	queueCycleEnded bool
	skipFailure     bool
	tagsRevision    int64
}

func newPlayback(onOpening func()) *windowsPlayback {
	audio.SetLatency(audio.LatencyPlayback)
	return &windowsPlayback{current: state{RepeatMode: "all"}, onOpening: onOpening}
}

func (p *windowsPlayback) close() {
	if p.native != nil {
		p.sampleListenTime()
		if p.native.cancelTags != nil {
			p.native.cancelTags()
		}
		if p.native.decoder != nil {
			p.native.decoder.cancel()
		}
		p.native.player.Close()
		p.native.stream.close()
		p.native = nil
	}
	p.ended = false
	p.queueCycleEnded = false
}

func (p *windowsPlayback) finish() {
	if p.native != nil {
		p.sampleNative()
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	p.saveSession(ctx)
	cancel()
	p.close()
	p.flushListenTime(context.Background())
}

func (p *windowsPlayback) sampleListenTime() {
	track := p.native
	if track == nil || !track.started {
		return
	}
	position := track.player.Position()
	if delta := position - track.listenPosition; delta > 0 {
		p.pendingListen += delta
		track.heard = true
	}
	track.listenPosition = position
}

func (p *windowsPlayback) flushListenTime(ctx context.Context) {
	ms := p.pendingListen.Milliseconds()
	if ms <= 0 || ctx.Err() != nil {
		return
	}
	request, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := recordListening(request, nil, ms, time.Now()); err != nil {
		log.Printf("写入听歌时长失败：%v", err)
		return
	}
	p.pendingListen -= time.Duration(ms) * time.Millisecond
}

func (p *windowsPlayback) reorder() {
	p.queue = slices.Clone(p.original)
	if p.current.ShuffleEnabled {
		rand.Shuffle(len(p.queue), func(i, j int) {
			p.queue[i], p.queue[j] = p.queue[j], p.queue[i]
		})
	}
}

func (p *windowsPlayback) load(ctx context.Context, id string, paused bool, position int64) {
	p.skipFailure = false
	if id != "" && p.onOpening != nil {
		p.onOpening()
	}
	p.current = state{
		SongID:         id,
		ShuffleEnabled: p.current.ShuffleEnabled,
		RepeatMode:     p.current.RepeatMode,
	}
	item, err := loadPlaybackSource(ctx, id)
	if err != nil {
		p.current.PlaybackError = playbackSourceError(err)
		p.skipFailure = !paused && ctx.Err() == nil && p.current.PlaybackError != playbackWebDAVAuth
		return
	}
	p.current.Song = item.Song
	if item.Song != nil {
		p.current.DurationMs = item.Song.DurationMs
	}

	track := &nativeTrack{sourceType: item.SourceType, stream: item.stream}
	defer func() {
		if p.native != track {
			track.stream.close()
		}
	}()
	if item.Location.Kind == "file" {
		if failure := localPlaybackFileError(item.Location.Path); failure != "" {
			p.current.PlaybackError = failure
			p.skipFailure = !paused
			return
		}
		switch strings.ToLower(filepath.Ext(item.Location.Path)) {
		case ".wav", ".mp3":
			if file, err := os.Open(item.Location.Path); err == nil {
				track.player, err = audio.OpenStream(file)
				if err != nil {
					file.Close()
				}
			}
		}
	}
	if track.player == nil {
		input := item.Location.Path
		if item.Location.Kind == "http" {
			input = item.Location.URL
		}
		decoder, err := newDecodedTrack(item.Location.Kind, input)
		if err != nil {
			p.current.PlaybackError = err.Error()
			if errors.Is(err, errInvalidDecoderInput) {
				p.current.PlaybackError = playbackFileMissing
				if item.SourceType == "ONLINE" {
					p.current.PlaybackError = playbackOnlineResolveFailed
				}
				p.skipFailure = !paused && ctx.Err() == nil
			}
			return
		}
		track.decoder = decoder
		track.player = audio.NewPlayer(decoder)
	}
	p.native = track
	track.player.OnEnd(func() { track.ended.Store(true) })
	if p.current.DurationMs > 0 {
		position = min(position, p.current.DurationMs)
	}
	if position > 0 {
		p.seekNative(time.Duration(position) * time.Millisecond)
	}
	if !paused {
		track.started = true
		track.player.Play()
	}
}

func (p *windowsPlayback) sampleNative() {
	track := p.native
	p.ended = track.ended.Load()
	p.current.IsPlaying = track.player.Playing()
	p.current.PositionMs = track.player.Position().Milliseconds()
	if duration := track.player.Duration().Milliseconds(); duration > 0 {
		p.current.DurationMs = duration
	}
	if p.ended && p.current.DurationMs > 0 {
		p.current.PositionMs = p.current.DurationMs
	}
}

func (p *windowsPlayback) switchTo(ctx context.Context, id string, paused bool) {
	p.close()
	p.load(ctx, id, paused, 0)
}

func (p *windowsPlayback) request(ctx context.Context, cmd command, out *state) error {
	if !p.sessionRead {
		p.restoreSession(ctx)
	}
	p.sampleListenTime()
	previousTrack := p.native
	p.collectPlaybackTags()
	if track := p.native; track != nil && track.heard && !track.tagsScanned &&
		(track.decoder == nil || !track.decoder.failed.Load()) &&
		audio.Err() == nil {
		track.tagsScanned = true
		p.scanPlaybackTags(track)
	}
	index := slices.Index(p.queue, p.current.SongID)
	switch cmd.path {
	case "/player/play", "/player/queue-play", "/player/next", "/player/previous",
		"/player/queue-clear":
		p.attemptedSongs = nil
	case "/player/pause":
		p.skipFailure = false
	}
	sourceNotice := ""
	switch cmd.path {
	case "/player/source-remove":
		var result struct {
			SongIDs []string
			Message string
		}
		if args, ok := cmd.body.(map[string]string); ok && (args["type"] == "LOCAL" || args["type"] == "WEBDAV") {
			ids, message, err := removeDesktopSource(ctx, args["id"], args["type"])
			if err != nil {
				return err
			}
			result.SongIDs, result.Message = ids, message
		} else {
			args, ok := cmd.body.(map[string]string)
			if !ok || args["type"] != "ONLINE" {
				return errors.New("不支持的音源类型")
			}
			body := map[string]any{"id": args["id"], "cleanup": true}
			if err := call(ctx, "/sources/lx-delete", body, &result); err != nil {
				return err
			}
			if len(result.SongIDs) > 0 && removeListeningHistory(ctx, result.SongIDs) != nil {
				result.Message = "删除成功，部分播放记录未能清理"
			}
		}
		p.removeSourceSongs(ctx, result.SongIDs, index)
		p.historyRevision++
		sourceNotice = result.Message
	case "/player/play":
		var scope struct {
			ID    string
			Queue []string
		}
		var err error
		scope.ID, scope.Queue, err = desktopQueue(ctx, cmd.body)
		if err != nil {
			return err
		}
		if scope.Queue == nil {
			if err := call(ctx, "/library/playback-queue", cmd.body, &scope); err != nil {
				return err
			}
		}
		id := scope.ID
		if !slices.Contains(scope.Queue, id) {
			return errors.New("曲目已不在当前列表")
		}
		if args, ok := cmd.body.(map[string]string); ok {
			if shuffle, ok := args["shuffle"]; ok {
				p.current.ShuffleEnabled = shuffle == "true"
			}
		}
		p.switchTo(ctx, id, false)
		p.original = scope.Queue
		p.reorder()
	case "/player/queue-add":
		args := cmd.body.(map[string]string)
		id := args["songId"]
		if !slices.Contains(p.queue, id) {
			track, err := loadQueueTrack(ctx, id)
			if err != nil {
				return err
			}
			if track.ID != id {
				return errors.New("曲目已不在曲库中")
			}
			wasEmpty := len(p.queue) == 0
			p.original = append(p.original, id)
			p.queue = append(p.queue, id)
			if wasEmpty {
				p.switchTo(ctx, id, false)
			}
		}
	case "/player/next", "/player/previous":
		p.skipFailure = false
		if len(p.queue) == 0 {
			p.current.PlaybackError = ""
		}
		canSeek := p.native != nil && !p.native.ended.Load() && (p.native.decoder == nil || !p.native.decoder.failed.Load()) &&
			p.current.PlaybackError == "" && audio.Err() == nil
		if cmd.path == "/player/previous" && p.native == nil && p.current.SongID != "" &&
			p.current.PlaybackError == "" && p.current.PositionMs > 3000 {
			p.current.PositionMs = 0
			break
		}
		if cmd.path == "/player/previous" && canSeek && p.native.player.Position().Milliseconds() > 3000 {
			p.seekNative(0)
		} else if len(p.queue) > 0 {
			target := (index + 1) % len(p.queue)
			if cmd.path == "/player/previous" {
				target = (max(index, 0) + len(p.queue) - 1) % len(p.queue)
			}
			p.switchTo(ctx, p.queue[target], false)
		}
	case "/player/queue-play", "/player/queue-remove":
		args := cmd.body.(map[string]any)
		id, target := args["songId"].(string), args["index"].(int)
		if target < 0 || target >= len(p.queue) || p.queue[target] != id {
			return errors.New("播放队列已变化，请重新选择")
		}
		if cmd.path == "/player/queue-play" {
			p.switchTo(ctx, id, false)
		} else {
			p.queue = slices.Delete(p.queue, target, target+1)
			p.original = slices.DeleteFunc(p.original, func(songID string) bool { return songID == id })
		}
	case "/player/queue-clear":
		if !slices.Equal(p.queue, cmd.body.(map[string][]string)["expected"]) {
			return errors.New("播放队列已变化，请重新确认")
		}
		p.original, p.queue = nil, nil
		p.skipFailure = false
	case "/player/shuffle":
		enabled := cmd.body.(map[string]bool)["enabled"]
		if enabled != p.current.ShuffleEnabled {
			p.current.ShuffleEnabled = enabled
			p.reorder()
		}
	case "/player/repeat":
		p.current.RepeatMode = cmd.body.(map[string]string)["mode"]
	case "/player/toggle":
		p.toggle(ctx)
	case "/player/resume":
		p.resume(ctx)
	case "/player/pause":
		if p.native != nil && p.native.player.Playing() {
			p.native.player.Pause()
		}
	case "/player/retry", "/player/clear-error":
		id := cmd.body.(map[string]string)["songId"]
		if id == p.current.SongID {
			p.current.PlaybackError = ""
			p.skipFailure = false
			if cmd.path == "/player/retry" && id != "" && len(p.queue) > 0 {
				p.attemptedSongs = nil
				p.switchTo(ctx, p.queue[max(index, 0)], false)
			}
		}
	case "/player/seek":
		if err := p.seek(cmd); err != nil {
			return err
		}
	case "/player/state":
		if p.native != nil {
			p.sampleNative()
			if p.native.decoder != nil && p.native.decoder.failed.Load() {
				status := 0
				if p.native.stream != nil {
					status = int(p.native.stream.status.Load())
				}
				p.close()
				p.current.IsPlaying = false
				p.current.PlaybackError, p.skipFailure = classifyPlaybackFailure(status)
			} else if err := audio.Err(); err != nil && (p.current.IsPlaying || p.ended) {
				p.close()
				p.current.IsPlaying = false
				p.current.PlaybackError = "无法打开音频输出：" + err.Error()
			}
		}
		if p.ended && !p.queueCycleEnded {
			if index >= 0 {
				p.recordPlaybackAttempt(p.current.SongID)
			}
			switch {
			case p.current.RepeatMode == "one":
				p.switchTo(ctx, p.current.SongID, false)
			case len(p.queue) == 0:
				p.queueCycleEnded = true
			case len(p.queue) > 1 && p.allQueueSongsAttempted():
				p.queueCycleEnded = true
				p.attemptedSongs = nil
			default:
				p.switchTo(ctx, p.queue[(index+1)%len(p.queue)], false)
			}
		}
	default:
		return errors.New("不支持的播放操作")
	}
	if cmd.path == "/player/state" && (p.pendingListen >= 20*time.Second || previousTrack != p.native || !p.current.IsPlaying) {
		p.flushListenTime(ctx)
	}
	if p.native != nil {
		p.sampleNative()
	}
	if p.skipFailure && ctx.Err() == nil {
		p.skipFailure = false
		p.recordPlaybackAttempt(p.current.SongID)
		if next := nextPlayableAfterFailure(p.queue, p.current.SongID, p.attemptedSongs); next != "" {
			p.switchTo(ctx, next, false)
		}
	}
	if track := p.native; track != nil && track.started && !track.recorded && ctx.Err() == nil && !time.Now().Before(track.retryRecord) {
		recording, cancel := context.WithTimeout(ctx, 2*time.Second)
		entry, err := historyEntryFor(recording, p.current.SongID)
		if err == nil {
			err = recordListening(recording, &entry, 0, time.Now())
		}
		cancel()
		if err == nil {
			track.recorded = true
			p.historyRevision++
		} else {
			track.retryRecord = time.Now().Add(5 * time.Second)
			log.Printf("写入历史记录失败：%v", err)
		}
	}
	if cmd.path != "/player/state" || time.Since(p.lastSessionSave) >= 5*time.Second {
		p.saveSession(ctx)
	}
	*out = p.current
	out.SourceNotice = sourceNotice
	out.HistoryRevision = p.historyRevision
	out.TagsRevision = p.tagsRevision
	out.Queue = slices.Clone(p.queue)
	if index := slices.Index(p.queue, p.current.SongID); index >= 0 {
		out.QueueIndex = &index
	}
	return nil
}

func (p *windowsPlayback) removeSourceSongs(ctx context.Context, ids []string, currentIndex int) {
	removed := make(map[string]bool, len(ids))
	for _, id := range ids {
		removed[id] = true
	}
	currentRemoved := removed[p.current.SongID]
	next := ""
	if currentRemoved {
		for offset := 1; offset <= len(p.queue); offset++ {
			id := p.queue[(currentIndex+offset)%len(p.queue)]
			if !removed[id] {
				next = id
				break
			}
		}
	}
	drop := func(id string) bool { return removed[id] }
	p.queue = slices.DeleteFunc(p.queue, drop)
	p.original = slices.DeleteFunc(p.original, drop)
	if currentRemoved {
		paused := !p.current.IsPlaying && !p.ended && p.current.PlaybackError == ""
		p.close()
		if next == "" {
			p.clearCurrent()
		} else {
			p.load(ctx, next, paused, 0)
		}
	}
}

func (p *windowsPlayback) clearCurrent() {
	p.current = state{ShuffleEnabled: p.current.ShuffleEnabled, RepeatMode: p.current.RepeatMode}
}

func (p *windowsPlayback) toggle(ctx context.Context) {
	if p.native != nil && !p.native.ended.Load() && p.native.player.Playing() {
		p.native.player.Pause()
		return
	}
	p.resume(ctx)
}

func (p *windowsPlayback) resume(ctx context.Context) {
	if p.native != nil && !p.native.ended.Load() && p.native.player.Playing() {
		return
	}
	p.attemptedSongs = nil
	if p.native != nil {
		if p.native.ended.Load() {
			p.switchTo(ctx, p.current.SongID, false)
			return
		}
		p.native.started = true
		p.native.player.Play()
		return
	}
	if p.current.SongID != "" {
		id, position := p.current.SongID, p.current.PositionMs
		p.close()
		p.load(ctx, id, false, position)
		if p.native == nil {
			p.current.PositionMs = position
		}
	}
}

func (p *windowsPlayback) seek(cmd command) error {
	args := cmd.body.(map[string]any)
	if id, _ := args["songId"].(string); id != "" && p.current.SongID != id {
		return errors.New("歌曲已切换，请重新调整进度")
	}
	if p.native == nil && (p.current.SongID == "" || p.current.PlaybackError != "") {
		return errors.New("当前歌曲尚未就绪")
	}
	target := max(0, args["positionMs"].(int64))
	if p.current.DurationMs > 0 {
		target = min(target, p.current.DurationMs)
	}
	if p.native == nil {
		p.current.PositionMs = target
	} else {
		p.seekNative(time.Duration(target) * time.Millisecond)
	}
	return nil
}

func (p *windowsPlayback) seekNative(position time.Duration) {
	p.sampleListenTime()
	p.native.player.Seek(position)
	p.native.listenPosition = p.native.player.Position()
}

// 历史页保存的是用户看到的顺序，开播前再次确认曲目仍可用。
func desktopQueue(ctx context.Context, body any) (string, []string, error) {
	args, ok := body.(map[string]any)
	if !ok || args["scope"] != "history" {
		return libraryQueue(ctx, body)
	}
	ids, ok := args["songIds"].([]string)
	if !ok || len(onlineQueueIDs(ids)) > 0 {
		return "", nil, nil
	}
	id, _ := args["songId"].(string)
	playable, err := loadPlayableSongs(ctx, ids)
	if err != nil {
		return "", nil, err
	}
	var queue []string
	for _, key := range ids {
		if _, found := playable[key]; found {
			queue = append(queue, key)
		}
	}
	if !slices.Contains(queue, id) {
		return "", nil, errors.New("歌曲已不在曲库中")
	}
	return id, queue, nil
}
