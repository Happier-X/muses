package main

import (
	"context"
	"database/sql"
	"fmt"
	"path"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type downloadVersion struct {
	Extension, AudioQuality, Source, SourceType string
}

type downloadDuplicate struct {
	ID, Title, Quality, Message string
	Count                       int
	Versions                    []downloadVersion
	SongIDs                     []string
}

func (d *downloadDuplicate) loadVersions(ctx context.Context) error {
	if len(d.SongIDs) == 0 {
		return nil
	}
	return withLibrary(ctx, false, func(tx *sql.Tx) error {
		for _, id := range d.SongIDs[:min(len(d.SongIDs), 5)] {
			var v downloadVersion
			var file string
			err := tx.QueryRowContext(ctx, `SELECT s.path,coalesce(s.audioQuality,''),coalesce(src.name,''),s.sourceType FROM songs s LEFT JOIN sources src ON src.id=s.sourceId WHERE s.id=?`, id).Scan(&file, &v.AudioQuality, &v.Source, &v.SourceType)
			if err == sql.ErrNoRows {
				continue
			}
			if err != nil {
				return err
			}
			file, _, _ = strings.Cut(file, "?")
			file, _, _ = strings.Cut(file, "#")
			v.Extension = strings.TrimPrefix(path.Ext(file), ".")
			d.Versions = append(d.Versions, v)
		}
		return nil
	})
}

func (v downloadVersion) label() string {
	format := strings.ToUpper(v.Extension)
	switch format {
	case "MP3", "FLAC", "WAV", "M4A", "AAC", "OGG", "OPUS", "APE", "WMA", "DSF", "DFF":
	case "AIFF", "AIF":
		if v.AudioQuality != "" {
			format = ""
		}
	default:
		format = ""
	}
	quality := v.AudioQuality
	if quality == "" {
		quality = format
	} else if format != "" && format != quality {
		quality = format + " · " + quality
	}
	if strings.TrimSpace(quality) == "" {
		quality = "音质未确认"
	}
	source := v.Source
	if source == "" {
		source = "本地曲库"
		if v.SourceType == "WEBDAV" {
			source = "WebDAV"
		}
	}
	return quality + " · " + source
}

func (d downloadDuplicate) description() string {
	if d.ID == "" || d.Message != "" {
		return d.Message
	}
	var text strings.Builder
	fmt.Fprintf(&text, "曲库中已存在「%s」：\n", d.Title)
	shown := min(len(d.Versions), 5)
	for _, v := range d.Versions[:shown] {
		fmt.Fprintln(&text, v.label())
	}
	if d.Count > shown {
		fmt.Fprintf(&text, "另有 %d 个版本\n", d.Count-shown)
	}
	label := downloadQualityLabel(d.Quality)
	if d.Quality == "flac" {
		label = "FLAC 无损"
	}
	fmt.Fprintf(&text, "\n本次选择：%s（实际音质以下载文件核验为准）。\n", label)
	text.WriteString("如果保存到其他位置，原文件仍会保留，曲库中可能出现重复歌曲。仍要继续下载吗？")
	return text.String()
}

func downloadDuplicateDialog() {
	view := ui.Current()
	hidden := view.WindowHidden()
	ctx, cancel := context.WithCancel(context.Background())
	cancelPoll := func() {}
	ui.OnCleanup(func() {
		cancel()
		cancelPoll()
	})
	type promptText struct{ ID, Message string }
	prompt := ui.NewSignal(promptText{})
	busy := ui.NewSignal(false)
	var answeredID string
	var poll func()
	schedule := func() {
		if hidden.Peek() {
			return
		}
		cancelPoll = view.After(2*time.Second, poll)
	}
	poll = func() {
		if busy.Peek() {
			schedule()
			return
		}
		go func() {
			request, stop := context.WithTimeout(ctx, 3*time.Second)
			defer stop()
			var next downloadDuplicate
			err := call(request, downloadsPath, map[string]string{"action": "duplicate"}, &next)
			if err == nil {
				_ = next.loadVersions(request)
			}
			view.Post(func() {
				if ctx.Err() != nil {
					return
				}
				if err == nil && !busy.Peek() && (next.ID == "" || next.ID != answeredID) {
					prompt.Set(promptText{next.ID, next.description()})
				}
				schedule()
			})
		}()
	}
	ui.Watch(hidden.Get, func(isHidden, _ bool) {
		cancelPoll()
		if !isHidden {
			schedule()
		}
	})
	ui.DynamicOn(prompt.Get, func(item promptText) {
		if item.ID == "" {
			return
		}
		open := ui.NewSignal(true)
		failure := ui.NewSignal("")
		respond := func(action string) {
			if busy.Peek() || prompt.Peek().ID != item.ID {
				return
			}
			busy.Set(true)
			failure.Set("")
			go func() {
				request, stop := context.WithTimeout(ctx, 12*time.Second)
				defer stop()
				var result downloadQueue
				err := call(request, downloadsPath, map[string]string{"action": action, "id": item.ID}, &result)
				view.Post(func() {
					if ctx.Err() != nil {
						return
					}
					busy.Set(false)
					if err != nil {
						failure.Set(err.Error())
						return
					}
					answeredID = item.ID
					prompt.Set(promptText{})
				})
			}()
		}
		ui.Watch(open.Get, func(visible, _ bool) {
			if !visible {
				open.Set(true)
				respond("decline")
			}
		})
		ui.Dialog(open, func(panel ui.Element) {
			panel.Label("曲库已存在这首歌").Style(s.Width(s.Fill), s.MaxWidth(420), s.Padding(24), s.Gap(12)).Children(func() {
				ui.Text("曲库已存在这首歌").Style(s.FontSize(20), s.FontWeight(s.Semibold))
				ui.Text(item.Message).Style(s.Width(s.Fill))
				ui.Dynamic(func() { chartMessage(failure.Get()) })
				ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					size := s.Of(s.Width(0), s.Grow(1), s.Height(44))
					ui.Button("取消").Style(size).Disabled(busy.Get).OnClick(func() { respond("decline") }).AutoFocus()
					ui.PrimaryButton("确定").Style(size).Disabled(busy.Get).OnClick(func() { respond("confirm") })
				})
			})
		})
	})
}
