package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"muses/mygo-client/internal/contract"
	meta "muses/mygo-client/internal/metadata"
)

var scrapeUploads struct {
	sync.Mutex
	ids []string
}
var pendingStore sync.Mutex

type pendingReply struct {
	Problem, Copy, Next string
	Tasks               []contract.PendingScrapeUpload
}

func pendingCommand(op, id string, args map[string]any) (pendingReply, error) {
	pendingStore.Lock()
	defer pendingStore.Unlock()
	if args == nil {
		args = map[string]any{}
	}
	args["action"] = "workflow"
	args["stage"] = "pendingAudio"
	args["cmd"] = op
	args["id"] = id
	args["directory"] = filepath.Join(appDataDirectory(), "pending-scrape-uploads")
	var v pendingReply
	raw, err := json.Marshal(args)
	if err != nil {
		return v, err
	}
	if err = json.Unmarshal(meta.Dispatch(raw), &v); err != nil {
		return v, err
	}
	if v.Problem != "" {
		return v, errors.New(v.Problem)
	}
	return v, nil
}

func pendingAction(ctx context.Context, op, id, value string, d downloadState) error {
	scrapeUploads.Lock()
	defer scrapeUploads.Unlock()
	if op == "exportScrapeUpload" {
		if slices.Contains(scrapeUploads.ids, id) {
			return errors.New("正在补传，请稍后重试")
		}
		r, err := pendingCommand("export", id, nil)
		if err != nil {
			return err
		}
		if r.Copy == "" {
			return invalidDownloadQueue
		}
		defer os.Remove(filepath.Dir(r.Copy))
		defer os.Remove(r.Copy)
		f, err := os.Open(r.Copy)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = saveDesktopCopy(ctx, d.prefs.String("download_device_directory"), filepath.Base(r.Copy), func(dst io.Writer) error { _, e := io.Copy(dst, f); return e })
		return err
	}
	ids := []string{id}
	if op == "retryScrapeBatch" && json.Unmarshal([]byte(value), &ids) != nil {
		return invalidDownloadQueue
	}
	running := len(scrapeUploads.ids) > 0
	for _, key := range ids {
		if key != "" && !slices.Contains(scrapeUploads.ids, key) {
			scrapeUploads.ids = append(scrapeUploads.ids, key)
		}
	}
	if !running && len(scrapeUploads.ids) > 0 {
		go retryPending()
	}
	return nil
}
func retryPending() {
	for {
		scrapeUploads.Lock()
		id := scrapeUploads.ids[0]
		scrapeUploads.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		if err := uploadPending(ctx, id); err != nil {
			pendingCommand("error", id, map[string]any{"message": err.Error()})
		}
		cancel()
		scrapeUploads.Lock()
		scrapeUploads.ids = scrapeUploads.ids[1:]
		more := len(scrapeUploads.ids) > 0
		scrapeUploads.Unlock()
		if !more {
			return
		}
	}
}

func uploadPending(ctx context.Context, id string) error {
	v, err := pendingCommand("list", "", nil)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(v.Tasks, func(t contract.PendingScrapeUpload) bool { return t.Id == id })
	if i < 0 {
		return staleDownloadQueue
	}
	task := v.Tasks[i]
	if _, err = pendingCommand("step", id, map[string]any{"phase": "start"}); err != nil {
		return err
	}
	row, err := scrapeSong(ctx, task.SongId)
	if err != nil {
		return err
	}
	if row.SourceType != "WEBDAV" || row.SourceID != task.SourceId || row.Path != task.Url {
		return changedScrape
	}
	davCredentials.RLock()
	defer davCredentials.RUnlock()
	dav, err := desktopDAV(ctx, row)
	if err != nil {
		return err
	}
	dir, err := os.OpenRoot(filepath.Join(appDataDirectory(), "pending-scrape-uploads"))
	if err != nil {
		return err
	}
	defer dir.Close()
	name := filepath.Join(id, task.FileName)
	for attempt := 0; attempt < 2; attempt++ {
		resp, e := dav.request(ctx, "GET", "", "")
		if e != nil {
			return e
		}
		tag := resp.Header.Get("ETag")
		hash := sha256.New()
		n, e := io.Copy(hash, io.LimitReader(resp.Body, (4<<30)+1))
		resp.Body.Close()
		if e != nil {
			return e
		}
		if resp.StatusCode != 200 || n > 4<<30 {
			return errors.New("无法校验远端文件")
		}
		digest := fmt.Sprintf("%x", hash.Sum(nil))
		if digest == task.PreparedHash {
			break
		}
		if attempt != 0 || digest != task.OriginalHash || !strings.HasPrefix(tag, "\"") || !strings.HasSuffix(tag, "\"") {
			return changedScrape
		}
		file, e := dir.Open(name)
		if e != nil {
			return e
		}
		e = putTaggedFile(ctx, dav, file, tag)
		file.Close()
		if e != nil {
			return e
		}
	}
	dav.cache.invalidate()
	err = withLibrary(ctx, true, func(tx *sql.Tx) error {
		old, ok, e := loadSongRow(ctx, tx, row.ID)
		if e != nil {
			return e
		}
		if !ok || old != row {
			return changedScrape
		}
		m := task.Metadata
		if m.Title != nil {
			row.Title = *m.Title
			row.MetaTitle = optionalText("scrape")
		}
		if m.Artist != nil {
			row.Artist = optionalText(*m.Artist)
			row.MetaArtist = optionalText("scrape")
		}
		if m.Album != nil {
			row.AlbumTitle = optionalText(*m.Album)
			row.MetaAlbum = optionalText("scrape")
		}
		if m.CoverUri != nil {
			row.CoverURI = optionalText(*m.CoverUri)
			row.MetaCover = optionalText("scrape")
		}
		if m.Lyrics != nil {
			row.Lyrics = optionalText(*m.Lyrics)
			row.LyricsSource = optionalText("scrape")
		}
		if m.LyricsFormat != nil {
			row.LyricsFormat = optionalText(*m.LyricsFormat)
		}
		return upsertSong(ctx, tx, row)
	})
	if err != nil {
		return err
	}
	if _, err = pendingCommand("done", id, nil); err != nil {
		return err
	}
	dir.Remove(name)
	dir.Remove(id)
	_, err = scrapeQueueEdit(ctx, "remove", []string{row.ID})
	return err
}

func putTaggedFile(ctx context.Context, dav *davStream, file *os.File, etag string) error {
	info, e := file.Stat()
	if e != nil {
		return e
	}
	if _, e = file.Seek(0, 0); e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(ctx, "PUT", dav.address, io.NopCloser(file))
	if e != nil {
		return e
	}
	req.ContentLength = info.Size()
	req.Header.Set("Authorization", dav.auth)
	req.Header.Set("If-Match", etag)
	client := *dav.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, e := client.Do(req)
	if e != nil {
		return e
	}
	resp.Body.Close()
	if resp.StatusCode != 200 && resp.StatusCode != 204 {
		return fmt.Errorf("WebDAV 拒绝修改（%d）", resp.StatusCode)
	}
	return nil
}
