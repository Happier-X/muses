package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"muses/mygo-client/internal/lyric"
	metasearch "muses/mygo-client/internal/metadata"
	"muses/mygo-client/internal/transfer"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

var sourceManager metasearch.SourceManager
var hostDownloads = downloadScheduler{migrateOnOpen: true}

type catalogCommand struct {
	Op, URL    string
	ExpectedMS int64
	Pages, IDs []string
}

type catalogEnvelope struct {
	catalogCommand
	metasearch.RequestHeader
}

func parseCatalogRequest(data []byte) (catalogEnvelope, bool) {
	var req catalogEnvelope
	if err := json.Unmarshal(data, &req); err != nil {
		// 其他命令的 action 和 stage 不受元数据类型约束，仍按原有命令结构校验。
		var mismatch *json.UnmarshalTypeError
		if !errors.As(err, &mismatch) {
			return catalogEnvelope{}, false
		}
		req = catalogEnvelope{}
		if json.Unmarshal(data, &req.catalogCommand) != nil {
			return catalogEnvelope{}, false
		}
	}
	switch req.Op {
	case "parseLyrics", "metadata", "scriptStore", "libraryRepository", "sourceManager", "downloadTags":
		return req, true
	default:
		return req, len(data) <= 1<<20
	}
}

func catalogDispatch(ctx context.Context, data []byte, lookup providerLookup) []byte {
	command, ok := parseCatalogRequest(data)
	if !ok {
		return []byte("[]")
	}
	return dispatchCatalogCommand(ctx, command, data, lookup)
}

func dispatchCatalogCommand(ctx context.Context, command catalogEnvelope, data []byte, lookup providerLookup) []byte {
	switch command.Op {
	case "sourceManager":
		if appDataDirectory() == "" {
			return []byte(`{"error":"未初始化音源目录"}`)
		}
		return sourceManager.Handle(data, filepath.Join(appDataDirectory(), "lxscripts"), hostSourceStore{ctx, hostDatabasePath()})
	case "libraryRepository":
		return repositoryReply(ctx, hostDatabasePath(), data)
	case "listening":
		return listeningRequest(ctx, data)
	case "downloadTags":
		return downloadTagsReply(ctx, data)
	case "downloadQueue":
		if appDataDirectory() == "" {
			return []byte(`{"error":"下载目录尚未初始化"}`)
		}
		return hostDownloads.reply(ctx, data)
	case "downloadCache":
		return transfer.CacheReply(ctx, data, transferDirectory())
	case "transferAudio":
		return audioTransfers.Dispatch(data, transferDirectory())
	case "tagCache":
		if runtime.GOOS != "android" || appDataDirectory() == "" {
			return []byte("null")
		}
		return metasearch.TagCache(data, filepath.Join(filepath.Dir(appDataDirectory()), "cache", "audio_tags"))
	case "audioCache":
		if runtime.GOOS != "android" || appDataDirectory() == "" {
			return []byte("null")
		}
		return metasearch.AudioCache(data, filepath.Join(filepath.Dir(appDataDirectory()), "cache", "webdav-cache"))
	case "scriptStore":
		if appDataDirectory() == "" {
			return []byte("{}")
		}
		return metasearch.Scripts(data, filepath.Join(appDataDirectory(), "lxscripts"))
	case "metadata":
		return command.RequestHeader.Dispatch(data)
	case "parseLyrics":
		return lyric.Dispatch(data)
	case "tracks":
		tracks := currentCatalog.selectTracks(command.Pages, command.IDs)
		b, err := json.Marshal(tracks)
		if err == nil {
			return b
		}
	case "probe":
		return audioProbes.check(ctx, command.URL, command.ExpectedMS)
	case "candidates":
		return catalogCandidates(ctx, data, lookup)
	}
	return []byte("[]")
}

func catalogMedia(ctx context.Context, rawURL string, image bool, expected int64) []byte {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil || req.URL.Host == "" || req.URL.User != nil || (req.URL.Scheme != "http" && req.URL.Scheme != "https") {
		return nil
	}
	inspect := expected >= metasearch.MinPreviewCheckMS
	if image {
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120.0.0.0 Safari/537.36")
	} else {
		req.Header.Set("User-Agent", "LX-Music-Mobile")
		req.Header.Set("Range", "bytes=0-0")
		if inspect {
			req.Header.Set("Range", "bytes=0-65535")
		}
	}
	client := http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil
	}
	kind, _, _ := strings.Cut(strings.ToLower(resp.Header.Get("Content-Type")), ";")
	kind = strings.TrimSpace(kind)
	if image {
		if !strings.HasPrefix(kind, "image/") {
			return nil
		}
		const limit = 2 << 20
		data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if err != nil || len(data) > limit {
			return nil
		}
		return data
	}
	if strings.HasPrefix(kind, "image/") || strings.HasPrefix(kind, "text/") || strings.HasSuffix(kind, "/json") || strings.HasSuffix(kind, "+json") {
		return nil
	}
	limit := int64(1)
	if inspect {
		limit = 65536
	}
	prefix, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil || len(prefix) == 0 {
		return nil
	}
	if inspect && metasearch.IsTruncatedAudio(audioHeaderDuration(prefix), expected) {
		return nil
	}
	return []byte{1}
}
