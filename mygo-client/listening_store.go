package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"muses/mygo-client/internal/preferences"
)

// 只在历史或统计页面可见时等待文件替换。设置、播放进度等无关写入不刷新列表。
func listenSnapshot(ctx context.Context, after string, keys ...string) (preferences.Snapshot, string, error) {
	cfg, err := platformUpdateConfig(ctx)
	if err != nil {
		return nil, "", err
	}
	var previousPath string
	var previous os.FileInfo
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	timeout := time.NewTimer(20 * time.Second)
	defer timeout.Stop()
	for first := true; ; first = false {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		path := listeningWatchPath(cfg.LegacySettings)
		info, err := os.Stat(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, "", err
		}
		if first || path != previousPath || info == nil && previous != nil || info != nil && (previous == nil || !info.ModTime().Equal(previous.ModTime()) || info.Size() != previous.Size() || !os.SameFile(info, previous)) {
			snapshot, err := readListening(ctx, path, keys...)
			if err != nil {
				return nil, "", err
			}
			h := sha256.New()
			for _, key := range keys {
				fmt.Fprintf(h, "%s\x00%s\x00", key, snapshot.String(key))
			}
			revision := fmt.Sprintf("%x", h.Sum(nil))
			if revision != after {
				return snapshot, revision, nil
			}
			previous, previousPath = info, path
		}
		select {
		case <-ctx.Done():
			return nil, "", ctx.Err()
		case <-timeout.C:
			return nil, after, nil
		case <-ticker.C:
		}
	}
}

func loadRecent(ctx context.Context, after string) (string, []historyEntry, error) {
	data, rev, err := listenSnapshot(ctx, after, "recent_plays")
	if err != nil || rev == after {
		return rev, nil, err
	}
	records, err := decodeRecent(ctx, data.String("recent_plays"))
	if err != nil {
		return "", nil, err
	}
	return rev, recentEntries(records, time.Now()), nil
}

func decodeRecent(ctx context.Context, value string) ([]recentRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if value == "" {
		return []recentRecord{}, nil
	}
	// 逐条借用解码器缓冲区，避免复制整份历史和每首歌的在线引用。
	type recentItem struct {
		SongID             string
		Title              *string
		Subtitle, CoverURI string
		PlayedAt           json.Number
	}
	read := jsonv2.UnmarshalFromFunc(func(d *jsontext.Decoder, dst *[]recentRecord) error {
		tok, err := d.ReadToken()
		if err != nil {
			return err
		}
		*dst = (*dst)[:0]
		if tok.Kind() == 'n' {
			return nil
		}
		if tok.Kind() != '[' {
			return errors.New("历史记录列表格式无效")
		}
		var row recentItem
		for d.PeekKind() != ']' {
			if err := ctx.Err(); err != nil {
				return err
			}
			entry, err := d.ReadValue()
			if err != nil {
				return err
			}
			row = recentItem{}
			if jsonv2.Unmarshal(entry, &row, json.DefaultOptionsV1(), json.ReportErrorsWithLegacySemantics(false)) != nil || row.SongID == "" || row.Title == nil {
				continue
			}
			played, err := row.PlayedAt.Int64()
			if err != nil {
				continue
			}
			*dst = append(*dst, recentRecord{SongID: row.SongID, Title: *row.Title, Subtitle: row.Subtitle, PlayedAt: played, HasCover: strings.TrimSpace(row.CoverURI) != ""})
		}
		_, err = d.ReadToken()
		return err
	})
	history := struct{ Entries []recentRecord }{Entries: []recentRecord{}}
	decodeErr := jsonv2.UnmarshalRead(strings.NewReader(value), &history, json.DefaultOptionsV1(), json.ReportErrorsWithLegacySemantics(false), jsonv2.WithUnmarshalers(read))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if decodeErr != nil {
		return nil, errors.New("历史记录格式无效")
	}
	return history.Entries, nil
}

// 设备和歌曲顺序影响同一首歌的元数据覆盖规则及并列排名，不能用无序映射迭代。
type orderedValues[T any] []orderedEntry[T]
type orderedEntry[T any] struct {
	key   string
	value T
}

func (v *orderedValues[T]) UnmarshalJSON(data []byte) error {
	dec := jsontext.NewDecoder(bytes.NewBuffer(data), json.DefaultOptionsV1(), json.ReportErrorsWithLegacySemantics(false))
	start, err := dec.ReadToken()
	if err != nil || start.Kind() != '{' {
		return errors.New("统计明细格式无效")
	}
	for dec.PeekKind() != '}' {
		key, err := dec.ReadToken()
		if err != nil {
			return err
		}
		name := key.String()
		var row T
		if err = jsonv2.UnmarshalDecode(dec, &row); err != nil {
			return err
		}
		*v = append(*v, orderedEntry[T]{name, row})
	}
	_, err = dec.ReadToken()
	return err
}

type statNumber int64

func (n *statNumber) UnmarshalJSON(raw []byte) error {
	value, err := strconv.ParseInt(strings.Trim(string(raw), `"`), 10, 64)
	if err == nil && value > 0 {
		*n = statNumber(value)
	}
	return nil
}
func (n statNumber) count() int { return int(min(n, 2147483647)) }

type storedDay struct {
	ListenMS  statNumber `json:"listenMs"`
	PlayCount statNumber `json:"playCount"`
}
type storedSong struct {
	Title     *string    `json:"title"`
	Subtitle  string     `json:"subtitle"`
	CoverURI  string     `json:"coverUri,omitempty"`
	PlayCount statNumber `json:"playCount"`
}
type storedStats struct {
	Version        json.Number               `json:"version,omitempty"`
	TotalListenMS  statNumber                `json:"totalListenMs"`
	TotalPlayCount statNumber                `json:"totalPlayCount"`
	Days           map[string]storedDay      `json:"days"`
	Songs          orderedValues[storedSong] `json:"songs"`
}

func (s storedStats) device() deviceStatistics {
	d := deviceStatistics{TotalListenMS: int64(s.TotalListenMS), TotalPlayCount: s.TotalPlayCount.count(), Days: make(map[string]dailyStatistics, len(s.Days)), Songs: make([]rankedSong, 0, len(s.Songs))}
	for day, r := range s.Days {
		d.Days[day] = dailyStatistics{ListenMS: int64(r.ListenMS), PlayCount: r.PlayCount.count()}
	}
	for _, item := range s.Songs {
		r := item.value
		if r.Title == nil {
			continue
		}
		d.Songs = append(d.Songs, rankedSong{SongID: item.key, Title: *r.Title, Subtitle: r.Subtitle, HasCover: strings.TrimSpace(r.CoverURI) != "", PlayCount: r.PlayCount.count()})
	}
	return d
}
func loadStatistics(ctx context.Context, after string) (playStatistics, error) {
	data, rev, err := listenSnapshot(ctx, after, "play_stats", "sync_remote_play_stats")
	if err != nil || rev == after {
		return playStatistics{Revision: rev}, err
	}
	var local storedStats
	var remote orderedValues[storedStats]
	if raw := data.String("play_stats"); raw != "" && json.Unmarshal([]byte(raw), &local) != nil {
		return playStatistics{}, errors.New("本机统计格式无效")
	}
	if raw := data.String("sync_remote_play_stats"); raw != "" && json.Unmarshal([]byte(raw), &remote) != nil {
		return playStatistics{}, errors.New("同步统计格式无效")
	}
	devices := []deviceStatistics{local.device()}
	for _, item := range remote {
		devices = append(devices, item.value.device())
	}
	return mergeStatistics(rev, devices), nil
}
