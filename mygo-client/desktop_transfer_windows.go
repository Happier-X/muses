package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"io"
	"muses/mygo-client/internal/contract"
	meta "muses/mygo-client/internal/metadata"
	"muses/mygo-client/internal/transfer"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (q *desktopQueue) run() {
	for {
		q.Lock()
		step, err := q.scheduler.step(context.Background(), downloadFileRequest{Session: "desktop", Event: "next"})
		if err != nil || step.Stop {
			q.scheduler.reset()
			q.cancel = nil
			q.Unlock()
			return
		}
		id := q.scheduler.active
		if step.FileId != nil {
			rows, pos, e := scheduledDownloadRows(context.Background())
			i, ok := pos[id]
			if e != nil || !ok {
				q.scheduler.reset()
				q.Unlock()
				return
			}
			step.Raw = rows[i]
		}
		var t contract.DownloadTask
		if json.Unmarshal(step.Raw, &t) != nil || t.Id != id {
			q.scheduler.reset()
			q.Unlock()
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		q.cancel, q.done = cancel, done
		q.scheduler.starting = ""
		q.Unlock()
		if err = q.execute(ctx, &t); err != nil {
			status, changes := desktopDownloadFailure(&t, err, ctx.Err() != nil)
			saveDesktopTask(context.Background(), &t, status, changes)
		}
		cancel()
		close(done)
	}
}

func desktopDownloadFailure(t *contract.DownloadTask, err error, paused bool) (contract.DownloadStatus, map[string]any) {
	status := contract.DownloadStatus("FAILED")
	changes := map[string]any{}
	var truncated *truncatedDownloadError
	if errors.As(err, &truncated) {
		changes = meta.RejectedAudioChanges()
	} else if t.LocalAudioPath != nil && t.Target != nil && t.Target.Kind == "WEBDAV" {
		status = "PENDING_UPLOAD"
	}
	message := err.Error()
	if paused {
		status, message = "PAUSED", "下载已暂停"
	}
	changes["error"], changes["failureStage"] = message, t.Status
	return status, changes
}

func saveDesktopTask(ctx context.Context, t *contract.DownloadTask, status contract.DownloadStatus, changes map[string]any) error {
	path := downloadQueuePath()
	unlock, err := lockPlayerFile(ctx, path)
	if err != nil {
		return err
	}
	defer unlock()
	raw, err := readDownloadQueueFile(ctx, path)
	if err != nil {
		return err
	}
	rows, i, err := downloadRows(raw, t.Id, t.Status)
	if err != nil {
		return err
	}
	if i < 0 {
		return staleDownloadQueue
	}
	var row downloadEdit
	if json.Unmarshal(rows[i], &row.fields) != nil {
		return invalidDownloadQueue
	}
	row.set("status", status, false)
	for k, v := range changes {
		row.set(k, v, v == nil)
	}
	rows[i], err = json.Marshal(row.fields)
	if err != nil {
		return err
	}
	if err = writeDownloadRows(ctx, path, rows); err == nil {
		t.Status = status
	}
	return err
}

func (q *desktopQueue) confirm(ctx context.Context, t *contract.DownloadTask) error {
	path, err := libraryPath(ctx)
	if err != nil {
		return err
	}
	artist := ""
	if t.Track.Artist != nil {
		artist = *t.Track.Artist
	}
	v, err := (repositoryRequest{Cmd: "matches", Title: t.Track.Title, Artist: artist}).execute(ctx, path)
	if err != nil {
		return err
	}
	ids := v.([]string)
	if len(ids) == 0 {
		return nil
	}
	answer := make(chan bool, 1)
	q.prompt.Lock()
	q.answer = answer
	q.duplicate = downloadDuplicate{ID: t.Id, Title: t.Track.Title, Quality: t.Quality, Count: len(ids), SongIDs: ids}
	q.prompt.Unlock()
	defer func() { q.prompt.Lock(); q.answer = nil; q.duplicate = downloadDuplicate{}; q.prompt.Unlock() }()
	select {
	case ok := <-answer:
		if ok {
			return nil
		}
		return errors.New("已取消重复下载")
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(5 * time.Minute):
		return errors.New("等待重复下载确认超时")
	}
}

type desktopProgress struct {
	Next, Probe, Error, Extension, Location string
	Done, Skipped, Expired, Unavailable     bool
	Warnings                                []string
	Decision                                contract.TransferDecision
}

func desktopTransfer(ctx context.Context, t *contract.DownloadTask, address string, upload any) (desktopProgress, error) {
	m := transfer.Manager{Inspect: inspectDownloadFile}
	key := rand.Text()
	dispatch := func(args map[string]any) (desktopProgress, error) {
		args["id"] = key
		b, err := json.Marshal(args)
		var p desktopProgress
		if err == nil {
			err = json.Unmarshal(m.Dispatch(b, transferDirectory()), &p)
		}
		return p, err
	}
	args := map[string]any{"action": "start", "task": t.Id, "directory": transferDirectory(), "url": address, "upload": upload, "validator": t.ResumeValidator}
	var p desktopProgress
	defer func() {
		if !p.Done {
			dispatch(map[string]any{"action": "cancel"})
		}
	}()
	for {
		if ctx.Err() != nil {
			return p, ctx.Err()
		}
		var err error
		p, err = dispatch(args)
		if err != nil {
			return p, err
		}
		if patch := p.Decision.Patch; patch != nil {
			if _, err = updateDownloadFile(ctx, downloadFileRequest{Cmd: "progress", ID: t.Id, Patch: *patch}); err != nil {
				return p, err
			}
		}
		if p.Error != "" {
			return p, errors.New(p.Error)
		}
		if p.Expired || p.Unavailable {
			return p, errors.New("传输地址已失效，请重新开始")
		}
		if p.Done {
			return p, nil
		}
		args = map[string]any{"action": "poll"}
		if p.Next == "quality" {
			args = map[string]any{"action": "quality", "validator": p.Probe, "higher": false}
		}
	}
}

func (q *desktopQueue) execute(ctx context.Context, t *contract.DownloadTask) error {
	if !downloadTaskFolder.MatchString(t.Id) || !filepath.IsLocal(t.Id) || t.Target == nil {
		return invalidDownloadQueue
	}
	d, err := readDownloadState(ctx, false)
	if err != nil {
		return err
	}
	source := ""
	if t.Target.SourceId != nil {
		source = *t.Target.SourceId
	}
	target := storedDownloadTarget{Kind: string(t.Target.Kind), SourceID: source, Directory: t.Target.Directory}
	if _, err = desktopTarget(d, target.key()); err != nil {
		return err
	}
	if err = saveDesktopTask(ctx, t, "PREPARING", map[string]any{"error": nil, "failureStage": nil}); err != nil {
		return err
	}
	resume := t.LocalAudioPath != nil
	if resume {
		if _, err := inspectTaskAudio(ctx, t, filepath.Base(*t.LocalAudioPath)); err != nil {
			return err
		}
	} else {
		if err = q.confirm(ctx, t); err != nil {
			return err
		}
		if t.Quality == "" {
			t.Quality = "320k"
		}
		address, err := resolveLX(ctx, t.Track.Reference, "musicUrl", t.Quality)
		if err != nil {
			return err
		}
		if err = os.MkdirAll(filepath.Join(transferDirectory(), t.Id), 0700); err != nil {
			return err
		}
		dir, err := openDownloadFolder(t.Id)
		if err != nil {
			return err
		}
		defer dir.Close()
		if err = saveDesktopTask(ctx, t, "DOWNLOADING", nil); err != nil {
			return err
		}
		p, err := desktopTransfer(ctx, t, address, nil)
		if err != nil {
			return err
		}
		if p.Extension == "" {
			return errors.New("未识别的音频格式")
		}
		inspection, err := inspectTaskAudio(ctx, t, "audio.part")
		if err != nil {
			return err
		}
		report := meta.DesktopQualityReport(p.Extension, t.Quality, inspection)
		if err = saveDesktopTask(ctx, t, "METADATA", map[string]any{"actualQualityLabel": report.Label, "qualityWarning": report.Warning, "requestedQuality": t.Quality}); err != nil {
			return err
		}
		artist := ""
		if t.Track.Artist != nil {
			artist = *t.Track.Artist
		}
		name := meta.DownloadName(artist, t.Track.Title) + "." + p.Extension
		if !cacheAudioName(name) {
			return os.ErrInvalid
		}
		if t.Track.Lyrics == nil && (p.Extension == "mp3" || p.Extension == "flac") {
			timed, cancel := context.WithTimeout(ctx, 8*time.Second)
			raw, e := resolveLX(timed, t.Track.Reference, "lyric", "")
			cancel()
			var doc struct{ Lyric, Lxlyric string }
			if e == nil && json.Unmarshal([]byte(raw), &doc) == nil {
				if doc.Lyric == "" {
					doc.Lyric = doc.Lxlyric
				}
				if doc.Lyric != "" {
					t.Track.Lyrics = &doc.Lyric
				}
			}
		}
		req := downloadTagRequest{ID: t.Id, Name: name, Changes: contract.ScrapeChanges{Title: &t.Track.Title, Artist: t.Track.Artist, Album: t.Track.Album, Lyrics: t.Track.Lyrics}}
		if t.Track.CoverUri != nil && strings.HasPrefix(*t.Track.CoverUri, "https://") {
			req.Cmd = "remote"
			req.URLs = []string{*t.Track.CoverUri}
		}
		digest := writeDownloadTags(ctx, &req)
		if digest == "" {
			h := sha256.New()
			if err = copyPart(ctx, dir, name, h); err != nil {
				return err
			}
			digest = hex.EncodeToString(h.Sum(nil))
			t.Warnings = append(t.Warnings, "未能内嵌标签，已保留原始音频")
		}
		local := filepath.Join(transferDirectory(), t.Id, name)
		t.LocalAudioPath, t.LocalAudioHash = &local, &digest
		if err = saveDesktopTask(ctx, t, "SAVING", map[string]any{"localAudioPath": local, "localAudioHash": digest, "localLyrics": t.Track.Lyrics, "warnings": t.Warnings}); err != nil {
			return err
		}
	}
	location := ""
	if t.Target.Kind == "WEBDAV" {
		if err = verifiedAudio(ctx, *t, io.Discard); err != nil {
			return err
		}
		cfg, err := loadWebDavSettings(ctx, source)
		if err != nil {
			return err
		}
		secret, err := sourcePassword(source)
		if err != nil {
			return err
		}
		defer clear(secret)
		auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(cfg.Username+":"+string(secret)))
		if err = saveDesktopTask(ctx, t, "UPLOADING", nil); err != nil {
			return err
		}
		p, err := desktopTransfer(ctx, t, buildWebDavURL(cfg.URL, t.Target.Directory), map[string]any{"name": filepath.Base(*t.LocalAudioPath), "authorization": auth, "recover": resume, "confirmMS": 30000, "commitMS": 60000})
		if err != nil {
			return err
		}
		location = p.Location
		t.Warnings = append(t.Warnings, p.Warnings...)
		t.SkippedExisting = p.Skipped
	} else {
		location, err = exportDesktopAudio(ctx, *t, d)
		if err != nil {
			return err
		}
	}
	if source != "" && !t.SkippedExisting && location != "" {
		if t.Track.Lyrics == nil {
			t.Track.Lyrics = t.LocalLyrics
		}
		if err = registerDesktopDownload(*t, source, location); err != nil {
			t.Warnings = append(t.Warnings, "文件已保存，请刷新曲库："+err.Error())
		}
	}
	if err = saveDesktopTask(context.Background(), t, "COMPLETED", map[string]any{"savedLocation": location, "localAudioPath": nil, "localAudioHash": nil, "warnings": t.Warnings, "skippedExisting": t.SkippedExisting}); err != nil {
		return err
	}
	if dir, e := openDownloadFolder(t.Id); e == nil {
		dir.Remove("audio.part")
		dir.Remove(filepath.Base(*t.LocalAudioPath))
		dir.Close()
	}
	return nil
}

func verifiedAudio(ctx context.Context, t contract.DownloadTask, dst io.Writer) error {
	if t.LocalAudioPath == nil || t.LocalAudioHash == nil || !cacheAudioName(filepath.Base(*t.LocalAudioPath)) {
		return invalidDownloadQueue
	}
	dir, err := openDownloadFolder(t.Id)
	if err != nil {
		return err
	}
	defer dir.Close()
	h := sha256.New()
	if err = streamCacheFile(ctx, dir, filepath.Base(*t.LocalAudioPath), io.MultiWriter(dst, h), false); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != *t.LocalAudioHash {
		return errors.New("缓存校验失败，已停止写入")
	}
	return nil
}

func exportDesktopAudio(ctx context.Context, t contract.DownloadTask, d downloadState) (string, error) {
	folder := d.prefs.String("download_device_directory")
	if t.Target != nil && t.Target.Kind == "LOCAL" {
		folder = t.Target.Directory
	}
	if t.LocalAudioPath == nil {
		return "", invalidDownloadQueue
	}
	return saveDesktopCopy(ctx, folder, filepath.Base(*t.LocalAudioPath), func(w io.Writer) error { return verifiedAudio(ctx, t, w) })
}

// 补传导出使用 io.Copy，按块检查取消，避免继续占用下载队列。
type desktopCopyWriter struct {
	ctx context.Context
	dst io.Writer
}

func (w desktopCopyWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.dst.Write(p)
}

func saveDesktopCopy(ctx context.Context, folder, name string, copyFile func(io.Writer) error) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if folder == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		folder = filepath.Join(home, "Downloads", "Muses")
	}
	if !filepath.IsAbs(folder) {
		return "", invalidDownloadQueue
	}
	if err := os.MkdirAll(folder, 0755); err != nil {
		return "", err
	}
	if !cacheAudioName(name) {
		return "", os.ErrInvalid
	}
	f, err := os.CreateTemp(folder, ".muses-*.tmp")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	if err = ctx.Err(); err == nil {
		err = copyFile(desktopCopyWriter{ctx: ctx, dst: f})
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return "", err
	}
	ext := filepath.Ext(name)
	for i := 0; i < 1000; i++ {
		dest := filepath.Join(folder, name)
		if i > 0 {
			dest = filepath.Join(folder, fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), i, ext))
		}
		if err = ctx.Err(); err != nil {
			return "", err
		}
		srcPtr, e := windows.UTF16PtrFromString(f.Name())
		if e != nil {
			return "", e
		}
		dstPtr, e := windows.UTF16PtrFromString(dest)
		if e != nil {
			return "", e
		}
		if err = windows.MoveFile(srcPtr, dstPtr); !errors.Is(err, os.ErrExist) {
			return dest, err
		}
	}
	return "", os.ErrExist
}

func registerDesktopDownload(t contract.DownloadTask, source, location string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	track := t.Track
	row := songRow{ID: stableSongID(source, location), SourceID: source, SourceType: string(t.Target.Kind), Path: location, Title: track.Title, Artist: textColumn(track.Artist), AlbumTitle: textColumn(track.Album), DurationMs: track.DurationMs, DurationSec: track.DurationMs / 1000, CoverURI: textColumn(track.CoverUri), Lyrics: textColumn(track.Lyrics)}
	return withLibrary(ctx, true, func(tx *sql.Tx) error {
		var kind string
		if err := tx.QueryRowContext(ctx, "SELECT type FROM sources WHERE id=?", source).Scan(&kind); err != nil {
			return err
		}
		if kind != row.SourceType {
			return errors.New("目标音源已变化")
		}
		old, ok, err := loadSongRow(ctx, tx, row.ID)
		if err != nil {
			return err
		}
		if ok {
			row = mergeScannedSong(old, row)
		}
		return upsertSong(ctx, tx, row)
	})
}
