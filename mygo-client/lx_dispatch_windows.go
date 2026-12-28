package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"muses/mygo-client/internal/lyric"
	meta "muses/mygo-client/internal/metadata"
)

type lxInvocation struct {
	path, method, quality, value string
}
type lxProgram struct {
	ID, Source string
	SourceURL  *string
}

var packagedPrograms = sync.OnceValues(readPackagedPrograms)

func readPackagedPrograms() ([]lxProgram, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(filepath.Dir(exe), "lxscripts")
	if dev := os.Getenv("MUSES_LX_BUNDLE_DIR"); filepath.IsAbs(dev) && windowsReleaseVersion == "开发版" {
		dir = dev
	}
	index, err := os.ReadFile(filepath.Join(dir, "index.tsv"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var programs []lxProgram
	for line := range strings.SplitSeq(string(index), "\n") {
		fields := strings.Split(strings.TrimSpace(line), "\t")
		if len(fields) < 2 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		if !filepath.IsLocal(fields[1]) || filepath.Base(fields[1]) != fields[1] {
			return nil, errors.New("内置音源路径无效")
		}
		data, err := os.ReadFile(filepath.Join(dir, fields[1]))
		if err != nil {
			return nil, err
		}
		p := lxProgram{ID: fields[0], Source: string(data)}
		if len(fields) > 2 {
			p.SourceURL = &fields[2]
		}
		programs = append(programs, p)
	}
	return programs, nil
}

func activePrograms(ctx context.Context, builtins bool) ([]lxProgram, error) {
	dir, err := lxDirectory(ctx)
	if err != nil {
		return nil, err
	}
	var bundles []lxProgram
	if builtins {
		cfg, err := builtinLxStatus(ctx, nil)
		if err != nil {
			return nil, err
		}
		builtins = cfg.Enabled
		if builtins {
			bundles, err = packagedPrograms()
			if err != nil {
				return nil, err
			}
		}
	}
	req, err := json.Marshal(map[string]any{"cmd": "active", "directory": dir, "includeBuiltins": builtins, "bundles": bundles})
	if err != nil {
		return nil, err
	}
	var result struct {
		Value []lxProgram
		Error string
	}
	if err = json.Unmarshal(meta.Scripts(req, dir), &result); err != nil {
		return nil, err
	}
	if result.Error != "" {
		return nil, errors.New(result.Error)
	}
	return result.Value, nil
}

func resolveLX(ctx context.Context, path, action, quality string) (string, error) {
	programs, err := activePrograms(ctx, true)
	if err != nil {
		return "", err
	}
	for _, program := range programs {
		if err = ctx.Err(); err != nil {
			return "", err
		}
		request := lxInvocation{path: path, method: action, quality: quality}
		_, err = runLxVM(ctx, program.Source, lxReadClient, &request)
		if err != nil || request.value == "" {
			continue
		}
		if action != "lyric" {
			u, err := url.Parse(request.value)
			if err != nil || !validLxURL(u) {
				continue
			}
		}
		return request.value, nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return "", errors.New("没有音源能处理该曲目，请检查音源是否启用")
}

func desktopTrack(ctx context.Context, id string) (savedOnlineSong, error) {
	var row songRow
	var found bool
	err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		var err error
		row, found, err = loadSongRow(ctx, tx, id)
		return err
	})
	if err != nil {
		return savedOnlineSong{}, err
	}
	if found && !row.Missing && row.SourceType == "ONLINE" && validTrackReference(row.Path) {
		return savedOnlineSong{ID: id, SourceID: row.SourceID, Path: row.Path, Title: row.Title, Artist: row.Artist.String, Album: row.AlbumTitle.String, DurationMS: row.DurationMs, CoverURI: row.CoverURI.String}, nil
	}
	tracks, err := desktopReferences(ctx, []string{id}, nil)
	if err != nil {
		return savedOnlineSong{}, err
	}
	if len(tracks) != 1 {
		return savedOnlineSong{}, errors.New("找不到在线曲目，请刷新列表")
	}
	return tracks[0], nil
}

func desktopLX(ctx context.Context, path string, body, out any) error {
	switch path {
	case "/sources/lx-stage":
		args := body.(map[string]string)
		info, err := runLxVM(ctx, args["script"], lxReadClient, &lxInvocation{})
		if err != nil {
			return err
		}
		if info == nil {
			return errors.New("脚本未声明可用音源")
		}
		var result lxValidation
		if _, err = saveLxDraft(ctx, args, &result, info); err != nil {
			return err
		}
		return desktopReply(out, result)
	case "/sources/lx-runtime":
		programs, err := activePrograms(ctx, body.(map[string]bool)["includeBuiltins"])
		if err != nil {
			return err
		}
		var rows []lxScript
		for _, p := range programs {
			info, err := runLxVM(ctx, p.Source, lxReadClient, &lxInvocation{})
			if ctx.Err() != nil {
				return ctx.Err()
			}
			item := lxScript{ID: p.ID, Enabled: true}
			if err != nil || info == nil {
				item.LoadError = "音源初始化失败"
			} else {
				item.Platforms, item.QualityKeys = info.Platforms, info.QualityKeys
			}
			rows = append(rows, item)
		}
		return desktopReply(out, map[string]any{"scripts": rows})
	case "/library/playback-source":
		s, err := desktopTrack(ctx, body.(map[string]string)["songId"])
		if err != nil {
			return err
		}
		var prefs playbackSettings
		if err = readPlaybackSettings(ctx, &prefs); err != nil {
			return err
		}
		address, err := resolveLX(ctx, s.Path, "musicUrl", prefs.Quality)
		if err != nil {
			return err
		}
		track := s.track()
		item := playbackSourceResult{SourceType: "ONLINE", Song: &track}
		item.Location.Kind, item.Location.URL = "http", address
		return desktopReply(out, item)
	default:
		u, err := url.Parse(path)
		if err != nil {
			return err
		}
		track, err := desktopTrack(ctx, u.Query().Get("songId"))
		if err != nil {
			return err
		}
		raw, err := resolveLX(ctx, track.Path, "lyric", "")
		if err != nil {
			return err
		}
		var result struct{ Lyric, Tlyric, Rlyric, Lxlyric string }
		if err = json.Unmarshal([]byte(raw), &result); err != nil {
			return err
		}
		data, _ := json.Marshal(map[string]any{"format": "lx", "raw": result.Lyric, "words": result.Lxlyric, "translation": result.Tlyric, "romanization": result.Rlyric})
		dest := out.(*lyrics)
		dest.Text, dest.Format = result.Lyric, "lx"
		if dest.Text == "" {
			dest.Text = result.Lxlyric
		}
		return json.Unmarshal(lyric.Dispatch(data), dest)
	}
}
