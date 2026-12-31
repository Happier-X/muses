package transfer

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"muses/mygo-client/internal/contract"
)

// 目录根由宿主初始化，调用方只能指定任务编号和受支持的缓存文件名。
func ValidTaskID(id string) bool { return identifier.MatchString(id) && filepath.IsLocal(id) }

func OpenTaskFolder(root, id string) (*os.Root, error) {
	if !filepath.IsAbs(root) || !ValidTaskID(id) {
		return nil, os.ErrInvalid
	}
	base, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer base.Close()
	info, err := base.Lstat(id)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, os.ErrInvalid
	}
	return base.OpenRoot(id)
}

type copyWriter struct {
	ctx context.Context
	dst io.Writer
}

func (w copyWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.dst.Write(p)
}

var cacheStageName = regexp.MustCompile(`^\.muses-edit-[A-Z2-7]{26,}\.(mp3|flac|wav|m4a|ogg|aac)$`)

func CacheAudioName(name string) bool {
	if !filepath.IsLocal(name) || filepath.Base(name) != name || cacheStageName.MatchString(name) {
		return false
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp3", ".flac", ".wav", ".m4a", ".ogg", ".aac":
		return true
	}
	return false
}

func SameAudioFile(before, after os.FileInfo) bool {
	return os.SameFile(before, after) && before.Size() == after.Size() && before.ModTime().Equal(after.ModTime())
}

// 只有写入成功才刷盘，始终关闭文件并保留最早的错误。
func FinishDownloadFile(f *os.File, err error) error {
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

// 限制读取量，避免源文件在复制过程中增长导致写入超出预算。
func CopyAudio(ctx context.Context, dst io.Writer, src io.Reader, limit int64) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return io.CopyBuffer(copyWriter{ctx: ctx, dst: dst}, io.LimitReader(src, limit), make([]byte, 256<<10))
}

// 校验和复制分片共用有界读取，读完再次确认源文件未被替换或截短。
func StreamCacheFile(ctx context.Context, dir *os.Root, name string, dst io.Writer, syncFile bool) error {
	info, err := dir.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return os.ErrInvalid
	}
	flags := os.O_RDONLY
	if syncFile {
		flags = os.O_RDWR
	}
	f, err := dir.OpenFile(name, flags, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	if syncFile {
		if err = f.Sync(); err != nil {
			return err
		}
	}
	n, err := CopyAudio(ctx, dst, f, info.Size())
	if err != nil {
		return err
	}
	if n != info.Size() {
		return io.ErrUnexpectedEOF
	}
	after, err := f.Stat()
	if err != nil || !SameAudioFile(info, after) {
		return os.ErrInvalid
	}
	return ctx.Err()
}

func CopyPart(ctx context.Context, dir *os.Root, stage string, digest io.Writer) error {
	dst, err := dir.OpenFile(stage, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	var out io.Writer = dst
	if digest != nil {
		out = io.MultiWriter(dst, digest)
	}
	err = StreamCacheFile(ctx, dir, "audio.part", out, false)
	if err = FinishDownloadFile(dst, err); err != nil {
		dir.Remove(stage)
	}
	return err
}

func removeCacheFile(dir *os.Root, name string) bool {
	info, err := dir.Lstat(name)
	return errors.Is(err, os.ErrNotExist) || err == nil && info.Mode().IsRegular() && dir.Remove(name) == nil
}

// 每个任务同一时间只有一个执行者。重试和完成时回收进程意外退出留下的编辑副本。
func cleanCacheEdits(dir *os.Root) bool {
	names, err := dir.Open(".")
	if err != nil {
		return false
	}
	defer names.Close()
	entries, err := names.ReadDir(-1)
	if err != nil {
		return false
	}
	ok := true
	for _, entry := range entries {
		if (entry.Name() == coverFile || cacheStageName.MatchString(entry.Name())) && !removeCacheFile(dir, entry.Name()) {
			ok = false
		}
	}
	return ok
}

type CacheCommand struct {
	Cmd, ID, Event, Name, Stage string
	Written                     bool
}

func (req CacheCommand) Apply(ctx context.Context, root string) (any, error) {
	if req.Cmd == "backup" {
		return ManageBackup(ctx, root, req.ID, req.Event), nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := OpenTaskFolder(root, req.ID)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	if req.Cmd == "cacheClean" {
		switch req.Event {
		case "abort":
			return cacheStageName.MatchString(req.Name) && removeCacheFile(dir, req.Name), nil
		case "part":
			return removeCacheFile(dir, "audio.part"), nil
		case "complete":
			if !CacheAudioName(req.Name) {
				return false, nil
			}
			edits := cleanCacheEdits(dir)
			part := removeCacheFile(dir, "audio.part")
			backup := removeCacheFile(dir, "audio.fallback")
			return removeCacheFile(dir, req.Name) && part && backup && edits, nil
		}
		return false, nil
	}
	if !CacheAudioName(req.Name) {
		return nil, os.ErrInvalid
	}
	ext := strings.ToLower(filepath.Ext(req.Name))
	if req.Cmd == "cacheStage" {
		cleanCacheEdits(dir)
		stage := ".muses-edit-" + rand.Text() + ext
		if err = CopyPart(ctx, dir, stage, nil); err != nil {
			return nil, err
		}
		return stage, nil
	}
	if req.Cmd != "cacheFinish" || !cacheStageName.MatchString(req.Stage) || filepath.Ext(req.Stage) != ext || strings.EqualFold(req.Name, req.Stage) {
		return nil, os.ErrInvalid
	}
	digest := sha256.New()
	result := contract.CacheResult{}
	if req.Written {
		err = StreamCacheFile(ctx, dir, req.Stage, digest, true)
	} else {
		// 标签库可能已截短或移除编辑文件，重新从未修改的分片恢复。
		if !removeCacheFile(dir, req.Stage) {
			return nil, os.ErrInvalid
		}
		err = CopyPart(ctx, dir, req.Stage, digest)
		result.Warning = new("歌曲信息内嵌失败，已跳过，可稍后刮削")
	}
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = dir.Rename(req.Stage, req.Name); err != nil {
		return nil, err
	}
	result.Hash = new(hex.EncodeToString(digest.Sum(nil)))
	return result, nil
}

func ManageBackup(ctx context.Context, root, id, event string) bool {
	const part, backup = "audio.part", "audio.fallback"
	if ctx.Err() != nil {
		return false
	}
	dir, err := OpenTaskFolder(root, id)
	if err != nil {
		return false
	}
	defer dir.Close()
	switch event {
	case "clear":
		err = dir.Remove(backup)
		return err == nil || errors.Is(err, os.ErrNotExist)
	case "restore":
		info, err := dir.Lstat(backup)
		return err == nil && info.Mode().IsRegular() && info.Size() > 0 && ctx.Err() == nil && dir.Rename(backup, part) == nil
	case "save":
		name := ".fallback-" + rand.Text() + ".tmp"
		if CopyPart(ctx, dir, name, nil) != nil {
			return false
		}
		defer dir.Remove(name)
		return ctx.Err() == nil && dir.Rename(name, backup) == nil
	}
	return false
}

func CacheReply(ctx context.Context, data []byte, root string) []byte {
	var req CacheCommand
	if json.Unmarshal(data, &req) != nil {
		return []byte(`{"error":"缓存请求无效"}`)
	}
	value, err := req.Apply(ctx, root)
	if err != nil {
		return []byte(`{"error":"本地音频缓存写入失败，请检查磁盘空间后重试"}`)
	}
	b, _ := json.Marshal(map[string]any{"value": value})
	return b
}
