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
	"time"

	"muses/mygo-client/internal/contract"
	workflow "muses/mygo-client/internal/metadata"
	"muses/mygo-client/internal/transfer"
)

func openDownloadFolder(id string) (*os.Root, error) {
	return transfer.OpenTaskFolder(transferDirectory(), id)
}

type downloadTagRequest struct {
	Cmd, ID, Name string
	Changes       contract.ScrapeChanges
	Art           []byte
	URLs          []string
}

func downloadTagsReply(ctx context.Context, data []byte) []byte {
	var req downloadTagRequest
	if json.Unmarshal(data, &req) == nil && (req.Cmd == "embed" || req.Cmd == "remote" && len(req.URLs) <= 2 && len(req.Art) == 0) {
		if digest := writeDownloadTags(ctx, &req); digest != "" {
			var value any = digest
			if req.Cmd == "remote" {
				value = contract.DownloadEmbedResult{Hash: digest, Cover: len(req.Art) > 0}
			}
			reply, _ := json.Marshal(map[string]any{"value": value})
			return reply
		}
	}
	return []byte(`{"value":null}`)
}

// 下载和刮削共用标签改写规则。成功时读取位置停在第一帧音频。
func audioTagHeader(reader *bufio.Reader, path string, plan contract.TagPlan, cover []byte) []byte {
	var header []byte
	switch strings.ToLower(filepath.Ext(path)) {
	case ".flac":
		header = downloadFLACHeader(reader, plan, cover)
	case ".mp3":
		header = downloadMP3Header(reader, plan, cover)
	}
	if len(header) > maxLocalHeader {
		return nil
	}
	return header
}

// 直接从原始分片生成带标签的缓存，在一次顺序写入中计算校验值。
// 返回空串时由宿主处理不支持的标签结构，原始分片仍可用于重试。
func writeDownloadTags(ctx context.Context, req *downloadTagRequest) string {
	if ctx.Err() != nil || !transfer.CacheAudioName(req.Name) || len(req.Art) > 8<<20 {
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
	var plan contract.TagPlan
	if req.Cmd == "remote" {
		req.Art, plan = downloadRemoteCover(ctx, req.URLs, req.Changes)
	} else {
		plan = workflow.DownloadTagPlan(req.Changes, req.Art)
	}
	if plan.Error != nil || plan.Edits == nil || len(req.Art) > 0 && (plan.Mime == nil || plan.Width <= 0 || plan.Height <= 0) {
		return ""
	}
	for _, value := range plan.Edits {
		if strings.ContainsRune(value, 0) {
			return ""
		}
	}
	reader := bufio.NewReader(src)
	header := audioTagHeader(reader, req.Name, plan, req.Art)
	if len(header) == 0 || ctx.Err() != nil {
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
	var copied int64
	if _, err = out.Write(header); err == nil {
		copied, err = transfer.CopyAudio(ctx, out, reader, info.Size())
	}
	if err == nil {
		err = ctx.Err()
	}
	if transfer.FinishDownloadFile(dst, err) != nil || copied == 0 {
		return ""
	}
	after, err := src.Stat()
	if err != nil || !transfer.SameAudioFile(info, after) {
		return ""
	}
	if ctx.Err() != nil || dir.Rename(name, req.Name) != nil {
		return ""
	}
	return hex.EncodeToString(digest.Sum(nil))
}

// 每个候选地址分摊超时预算，封面超时不取消后续音频写入。
func downloadRemoteCover(ctx context.Context, urls []string, changes contract.ScrapeChanges) ([]byte, contract.TagPlan) {
	deadline := time.Now().Add(8 * time.Second)
	for i, uri := range urls {
		if ctx.Err() != nil || !strings.HasPrefix(uri, "https://") && !strings.HasPrefix(uri, "http://") {
			continue
		}
		attempt, cancel := context.WithTimeout(ctx, time.Until(deadline)/time.Duration(len(urls)-i))
		data := readCoverInput(attempt, uri)
		cancel()
		if len(data) == 0 {
			continue
		}
		plan := workflow.DownloadTagPlan(changes, data)
		if plan.Error == nil && plan.Mime != nil && plan.Width > 0 && plan.Height > 0 {
			return data, plan
		}
	}
	return nil, workflow.DownloadTagPlan(changes, nil)
}
