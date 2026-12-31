package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"muses/mygo-client/internal/contract"
	"muses/mygo-client/internal/transfer"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// 引擎的下载和播放任务可独立换源。回调密钥只在本进程有效，与引擎密钥分离。
var catalogCallback = sync.OnceValue(func() string {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return ""
	}
	var secret [contract.CatalogTokenBytes]byte
	rand.Read(secret[:])
	token := hex.EncodeToString(secret[:])
	server := &http.Server{Handler: catalogHandler(token, queryCatalog), ReadTimeout: 3 * time.Second, WriteTimeout: 18 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 4096}
	go server.Serve(listener)
	return strconv.Itoa(listener.Addr().(*net.TCPAddr).Port) + ":" + token
})

func catalogHandler(token string, lookup providerLookup) http.Handler {
	slots := make(chan struct{}, 8)
	scheduler := downloadScheduler{inspect: inspectDownloadFile}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != contract.CatalogPath || r.Header.Get("Authorization") != "Bearer "+token {
			http.NotFound(w, r)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, contract.CatalogInputLimit))
		if err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		var cmd catalogCommand
		if json.Unmarshal(data, &cmd) != nil || len(data) > 1<<20 && cmd.Op != "parseLyrics" && cmd.Op != "metadata" && cmd.Op != "scriptStore" && cmd.Op != "libraryRepository" && cmd.Op != "sourceManager" && cmd.Op != "downloadTags" {
			w.Write([]byte("[]"))
			return
		}
		if cmd.Op == "downloadTags" {
			w.Write(downloadTagsReply(r.Context(), data))
			return
		}
		if cmd.Op == "downloadQueue" {
			w.Write(scheduler.reply(r.Context(), data))
			return
		}
		if cmd.Op == "invalidateDAV" {
			if cmd.URL == "" {
				w.Write([]byte("false"))
				return
			}
			w.Write([]byte(strconv.FormatBool(cacheForDAV(cmd.URL).invalidate())))
			return
		}
		if cmd.Op == "listeningHistory" {
			result, err := listeningCallback(r.Context(), cmd)
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.Write(result)
			return
		}
		w.Write(dispatchCatalogCommand(r.Context(), cmd, data, lookup))
	})
}

var audioTransfers = transfer.Manager{Inspect: inspectDownloadFile}

func transferDirectory() string { return filepath.Join(appDataDirectory(), "pending-downloads") }
