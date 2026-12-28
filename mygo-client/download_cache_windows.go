package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"muses/mygo-client/internal/contract"
	workflow "muses/mygo-client/internal/metadata"
)

var cacheStageName = regexp.MustCompile(`^\.muses-edit-[A-Z2-7]{26,}\.(mp3|flac|wav|m4a|ogg|aac)$`)

func cacheAudioName(name string) bool {
	if !filepath.IsLocal(name) || filepath.Base(name) != name || cacheStageName.MatchString(name) {
		return false
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp3", ".flac", ".wav", ".m4a", ".ogg", ".aac":
		return true
	}
	return false
}

// 校验和复制分片共用有界读取，读完再次确认源文件未被替换或截短。
func streamCacheFile(ctx context.Context, dir *os.Root, name string, dst io.Writer, syncFile bool) error {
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
	buf := make([]byte, 256<<10)
	for left := info.Size(); left > 0; {
		if err = ctx.Err(); err != nil {
			return err
		}
		block := buf[:min(int64(len(buf)), left)]
		if _, err = io.ReadFull(f, block); err != nil {
			return err
		}
		n, err := dst.Write(block)
		if err != nil {
			return err
		}
		if n != len(block) {
			return io.ErrShortWrite
		}
		left -= int64(n)
	}
	after, err := f.Stat()
	if err != nil || !os.SameFile(info, after) || info.Size() != after.Size() || !info.ModTime().Equal(after.ModTime()) {
		return os.ErrInvalid
	}
	return ctx.Err()
}

func copyPart(ctx context.Context, dir *os.Root, stage string, digest io.Writer) error {
	dst, err := dir.OpenFile(stage, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	var out io.Writer = dst
	if digest != nil {
		out = io.MultiWriter(dst, digest)
	}
	err = streamCacheFile(ctx, dir, "audio.part", out, false)
	if err == nil {
		err = dst.Sync()
	}
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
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
		if cacheStageName.MatchString(entry.Name()) && !removeCacheFile(dir, entry.Name()) {
			ok = false
		}
	}
	return ok
}

func downloadCache(ctx context.Context, req downloadFileRequest) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := openDownloadFolder(req.ID)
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
			if !cacheAudioName(req.Name) {
				return false, nil
			}
			edits := cleanCacheEdits(dir)
			part := removeCacheFile(dir, "audio.part")
			backup := removeCacheFile(dir, "audio.fallback")
			return removeCacheFile(dir, req.Name) && part && backup && edits, nil
		}
		return false, nil
	}
	if !cacheAudioName(req.Name) {
		return nil, os.ErrInvalid
	}
	ext := strings.ToLower(filepath.Ext(req.Name))
	if req.Cmd == "cacheStage" {
		cleanCacheEdits(dir)
		stage := ".muses-edit-" + rand.Text() + ext
		if err = copyPart(ctx, dir, stage, nil); err != nil {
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
		err = streamCacheFile(ctx, dir, req.Stage, digest, true)
	} else {
		// 标签库可能已截短或移除编辑文件，重新从未修改的分片恢复。
		if !removeCacheFile(dir, req.Stage) {
			return nil, os.ErrInvalid
		}
		err = copyPart(ctx, dir, req.Stage, digest)
		result.Warning = new(workflow.DownloadTagWarning)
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
