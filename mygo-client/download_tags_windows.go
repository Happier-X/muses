package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"

	"muses/mygo-client/internal/contract"
	workflow "muses/mygo-client/internal/metadata"
)

type downloadTagRequest struct {
	Cmd, ID, Name string
	Changes       contract.ScrapeChanges
	Art           []byte
}

func downloadTagsReply(ctx context.Context, data []byte) []byte {
	var req downloadTagRequest
	if json.Unmarshal(data, &req) == nil && req.Cmd == "embed" {
		if digest := writeDownloadTags(ctx, req); digest != "" {
			reply, _ := json.Marshal(map[string]string{"value": digest})
			return reply
		}
	}
	return []byte(`{"value":null}`)
}

// 直接从原始分片生成带标签的缓存，在一次顺序写入中计算校验值。
// 返回空串时由宿主处理不支持的标签结构，原始分片仍可用于重试。
func writeDownloadTags(ctx context.Context, req downloadTagRequest) string {
	if ctx.Err() != nil || !filepath.IsLocal(req.Name) || filepath.Base(req.Name) != req.Name || len(req.Art) > 8<<20 {
		return ""
	}
	dir, err := openDownloadFolder(req.ID)
	if err != nil {
		return ""
	}
	defer dir.Close()
	info, err := dir.Lstat("audio.part")
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	src, err := dir.Open("audio.part")
	if err != nil {
		return ""
	}
	defer src.Close()
	plan := workflow.DownloadTagPlan(req.Changes, req.Art)
	if plan.Error != nil || plan.Edits == nil || len(req.Art) > 0 && (plan.Mime == nil || plan.Width <= 0 || plan.Height <= 0) {
		return ""
	}
	for _, value := range plan.Edits {
		if strings.ContainsRune(value, 0) {
			return ""
		}
	}
	reader := bufio.NewReader(src)
	var header []byte
	switch strings.ToLower(filepath.Ext(req.Name)) {
	case ".flac":
		header = downloadFLACHeader(reader, plan, req.Art)
	case ".mp3":
		header = downloadMP3Header(reader, plan, req.Art)
	}
	if len(header) == 0 || len(header) > maxLocalHeader || ctx.Err() != nil {
		return ""
	}
	name := ".tags-" + rand.Text() + ".tmp"
	dst, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return ""
	}
	defer dir.Remove(name)
	digest := sha256.New()
	out := io.MultiWriter(dst, digest)
	_, err = out.Write(header)
	buf := make([]byte, 256<<10)
	var copied int64
	for err == nil && ctx.Err() == nil {
		n, e := reader.Read(buf)
		if n > 0 {
			_, err = out.Write(buf[:n])
			copied += int64(n)
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			err = e
			break
		}
	}
	if err == nil && ctx.Err() == nil {
		err = dst.Sync()
	}
	closeErr := dst.Close()
	after, e := src.Stat()
	if err != nil || closeErr != nil || copied == 0 || e != nil || !os.SameFile(info, after) || info.Size() != after.Size() || !info.ModTime().Equal(after.ModTime()) {
		return ""
	}
	if ctx.Err() != nil || dir.Rename(name, req.Name) != nil {
		return ""
	}
	return hex.EncodeToString(digest.Sum(nil))
}
