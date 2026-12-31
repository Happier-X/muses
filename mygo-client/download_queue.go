package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"muses/mygo-client/internal/contract"
	"muses/mygo-client/internal/preferences"
)

func legacyDownloadSettings() string {
	return filepath.Join(appDataDirectory(), "muses_settings.preferences_pb")
}

// 安卓后台服务首次启动时迁移偏好队列。独立文件一旦创建，空队列也有权威性。
func initializeDownloadQueue(ctx context.Context) error {
	path := downloadQueuePath()
	unlock, err := lockPlayerFile(ctx, path)
	if err != nil {
		return err
	}
	defer unlock()
	if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	prefs, err := preferences.Load(legacyDownloadSettings(), "download_queue_v1")
	if err != nil {
		return err
	}
	raw := prefs.String("download_queue_v1")
	if raw == "" {
		raw = "[]"
	}
	rows, _, err := downloadRows([]byte(raw), "", "")
	if err != nil {
		return err
	}
	return writeDownloadRows(ctx, path, rows)
}

// 只读取到首条命中记录。进度通知、导出及入队查重都不需要解码歌词或在线引用。
func queryDownloadQueue(ctx context.Context, req downloadFileRequest) (any, error) {
	path := downloadQueuePath()
	unlock, err := lockPlayerFile(ctx, path)
	if err != nil {
		return nil, err
	}
	defer unlock()
	var dec *json.Decoder
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		prefs, e := preferences.Load(legacyDownloadSettings(), "download_queue_v1")
		if e != nil {
			return nil, e
		}
		raw := prefs.String("download_queue_v1")
		if raw == "" {
			return nil, nil
		}
		dec = json.NewDecoder(strings.NewReader(raw))
	} else if err != nil {
		return nil, err
	} else {
		defer file.Close()
		dec = json.NewDecoder(file)
	}
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('[') {
		return nil, invalidDownloadQueue
	}
	for dec.More() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row := contract.DownloadLookup{Quality: contract.DefaultQuality, Status: "WAITING"}
		if dec.Decode(&row) != nil || row.Id == "" || row.Track.Id == "" {
			return nil, invalidDownloadQueue
		}
		if req.Cmd == "notification" {
			if row.Status.Active() {
				return row.Status.Label() + " · " + row.Track.Title, nil
			}
			continue
		}
		if req.ByTrack && row.Track.Id == req.ID || !req.ByTrack && row.Id == req.ID {
			if row.Target != nil && row.Target.Kind == "" {
				row.Target.Kind = "DEVICE"
			}
			return row, nil
		}
	}
	if tok, err = dec.Token(); err != nil || tok != json.Delim(']') {
		return nil, invalidDownloadQueue
	}
	return nil, nil
}
