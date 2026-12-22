package main

import (
	"context"
	"fmt"
	"log"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const appUpdatePath = "/settings/app-update"

type appUpdateInfo struct {
	Version, Tag, AssetName, Notes, ReleasePage string
	SizeBytes                                   int64
	AutoUpdate, Background                      bool
	Unverified                                  bool
}

func appUpdateOutlineIcon(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="` + path + `"/></svg>`))
}

var (
	appUpdateInfoIcon  = appUpdateOutlineIcon("M12 12m-9 0a9 9 0 1 0 18 0a9 9 0 1 0 -18 0 M12 8h.01 M11 12h1v4h1")
	appUpdateShareIcon = appUpdateOutlineIcon("M3 12a3 3 0 1 0 6 0a3 3 0 1 0 -6 0 M15 6a3 3 0 1 0 6 0a3 3 0 1 0 -6 0 M15 18a3 3 0 1 0 6 0a3 3 0 1 0 -6 0 M8.7 10.7l6.6 -3.4 M8.7 13.3l6.6 3.4")
	appUpdateCloseIcon = appUpdateOutlineIcon("M18 6l-12 12 M6 6l12 12")
	appUpdateCheckIcon = appUpdateOutlineIcon("M3 12a9 9 0 1 0 18 0a9 9 0 1 0 -18 0 M9 12l2 2l4 -4")
)

type appUpdateState struct {
	Stage        string // idle、checking、available、downloading、ready
	Info         appUpdateInfo
	Bytes, Total int64
	Speed        int64
	Status       string
}

type updateDownloadProgress struct {
	Tag, Phase, Message string
	Bytes, Total        int64
	Speed               int64
}

type appUpdateSession struct {
	ctx         context.Context
	state       *ui.Signal[appUpdateState]
	installing  *ui.Signal[bool]
	downloadSeq int
}

func newAppUpdateSession(ctx context.Context, initial appUpdateState) *appUpdateSession {
	return &appUpdateSession{
		ctx:        ctx,
		state:      ui.NewSignal(initial),
		installing: ui.NewSignal(false),
	}
}

func (s *appUpdateSession) set(fn func(*appUpdateState)) {
	s.state.Update(func(st appUpdateState) appUpdateState {
		fn(&st)
		return st
	})
}

func displayAppVersion(version string) string {
	version = strings.TrimSuffix(version, "-miui")
	version, _, _ = strings.Cut(version, "-")
	return version
}

func formatUpdateMB(bytes int64) string {
	if bytes <= 0 {
		return "未知大小"
	}
	return fmt.Sprintf("%.1f MB", float64(bytes)/(1024*1024))
}

func appUpdateDownloadText(bytes, total int64) string {
	if total > 0 {
		percent := int(bytes * 100 / total)
		return fmt.Sprintf("正在下载 %s / %s（%d%%）", formatUpdateMB(bytes), formatUpdateMB(total), percent)
	}
	return "正在下载 " + formatUpdateMB(bytes)
}

func plainUpdateNotes(markdown string) string {
	lines := strings.Split(markdown, "\n")
	result := make([]string, 0, len(lines))
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || line == "---" {
			continue
		}
		text := line
		for _, prefix := range []string{"### ", "## ", "# "} {
			if strings.HasPrefix(text, prefix) {
				text = strings.TrimPrefix(text, prefix)
				break
			}
		}
		body := text
		for _, prefix := range []string{"- ", "* "} {
			if strings.HasPrefix(body, prefix) {
				body = strings.TrimPrefix(body, prefix)
				break
			}
		}
		if body != text {
			body = "· " + body
		}
		result = append(result, body)
	}
	return strings.ReplaceAll(strings.ReplaceAll(strings.Join(result, "\n"), "**", ""), "`", "")
}

func takeRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func appUpdateReadyBytes(st appUpdateState) int64 {
	if st.Bytes > 0 {
		return st.Bytes
	}
	return st.Total
}

func appUpdateSettings() {
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	session := newAppUpdateSession(ctx, appUpdateState{Stage: "idle"})
	auto := ui.NewSignal(true)
	loaded := ui.NewSignal(false)
	saving := ui.NewSignal(false)
	go func() {
		request, stop := context.WithTimeout(ctx, 10*time.Second)
		defer stop()
		var info appUpdateInfo
		if err := call(request, appUpdatePath, nil, &info); err != nil {
			return
		}
		mygo.RunOnMain(func() {
			if ctx.Err() != nil {
				return
			}
			auto.Set(info.AutoUpdate)
			loaded.Set(true)
			session.set(func(st *appUpdateState) {
				if st.Info.Version == "" {
					st.Info.Version = info.Version
				}
			})
			if info.Tag != "" && session.state.Peek().Stage == "idle" {
				session.set(func(st *appUpdateState) { st.Info = info; st.Stage = "available" })
				session.startDownload(info.Tag, "status")
			}
		})
	}()
	ui.Text("应用更新").Style(s.FontSize(15), s.FontWeight(s.Semibold))
	ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Surface), s.Radius(12)).Children(func() {
		summary := "后台下载，完成后可在这里安装"
		if runtime.GOOS == "windows" {
			summary = "后台下载，正常退出时安装并重启"
		}
		settingSwitchSummary("自动更新", summary, auto.Get, func() bool { return !loaded.Get() || saving.Get() }, func(value bool) {
			saving.Set(true)
			go func() {
				request, cancel := context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
				var info appUpdateInfo
				err := call(request, appUpdatePath, map[string]bool{"autoUpdate": value}, &info)
				mygo.RunOnMain(func() {
					if ctx.Err() != nil {
						return
					}
					if err == nil {
						auto.Set(info.AutoUpdate)
					} else {
						session.set(func(st *appUpdateState) { st.Status = "保存自动更新设置失败" })
					}
					saving.Set(false)
				})
			}()
		})
		appUpdatePanel(session)
	})
	ui.Text("关于").Style(s.FontSize(15), s.FontWeight(s.Semibold))
	ui.Row().Style(s.Width(s.Fill), s.Height(46), s.Padding(0, 12), s.Align(s.Center), s.Background(s.Palette.Surface), s.Radius(12)).Children(func() {
		ui.Text("Muses").Style(s.Grow(1))
		ui.Text(func() string { return displayAppVersion(session.state.Get().Info.Version) }).
			Style(s.TextColor(s.Palette.TextMuted))
	})
}

func appUpdatePanel(session *appUpdateSession) {
	view := ui.Current()
	notifiedReady := false
	ui.Watch(func() string { return session.state.Get().Stage }, func(stage, _ string) {
		if stage == "ready" {
			if !notifiedReady {
				notifiedReady = true
				view.Toast("下载完成，点击安装")
			}
		} else {
			notifiedReady = false
		}
	})
	iconBox := func(icon *ui.SVG) {
		ui.Row().Style(s.Width(36), s.Height(36), s.Shrink(0), s.Align(s.Center), s.Justify(s.Center), s.Radius(10),
			s.Background(func() s.Color { return view.Theme().Resolve(s.Palette.Accent).Alpha(.12) })).Children(func() {
			ui.Icon(icon).Style(s.FontSize(20), s.TextColor(s.Palette.Accent))
		})
	}
	row := func(title, summary string, icon *ui.SVG, disabled func() bool, action func()) {
		if disabled == nil {
			disabled = func() bool { return false }
		}
		ui.Button("").Label(title).Style(s.Width(s.Fill), s.MinHeight(52), s.Padding(16), s.Radius(0),
			s.Background(s.Transparent), s.BorderWidth(0), s.Hover(s.Background(s.Palette.SurfaceHover)),
			s.Pressed(s.Background(s.Palette.SurfacePressed)), pressMotion).Disabled(disabled).OnClick(action).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				iconBox(icon)
				ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(3)).Children(func() {
					ui.Text(title).Style(s.FontSize(16))
					if summary != "" {
						ui.Text(summary).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
					}
				})
				ui.Icon(chevronRightIcon).Style(s.FontSize(16), s.Shrink(0), s.TextColor(s.Palette.TextMuted))
			})
		})
	}
	ui.Button("").Label("检查更新").Style(s.Width(s.Fill), s.MinHeight(52), s.Padding(16), s.Radius(0),
		s.Background(s.Transparent), s.BorderWidth(0), s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)), pressMotion).Disabled(func() bool {
		return session.state.Get().Stage != "idle"
	}).OnClick(session.check).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			iconBox(refreshIcon)
			ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(3)).Children(func() {
				ui.Text("检查更新").Style(s.FontSize(16))
				ui.Text(func() string {
					st := session.state.Get()
					switch st.Stage {
					case "checking":
						return "正在检查更新…"
					case "downloading":
						return "正在下载更新包…"
					default:
						return "当前版本 " + st.Info.Version
					}
				}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
			})
			ui.Icon(chevronRightIcon).Style(s.FontSize(16), s.Shrink(0), s.TextColor(s.Palette.TextMuted))
		})
	})
	ui.Dynamic(func() {
		st := session.state.Get()
		switch st.Stage {
		case "available":
			ui.Column().Style(s.Width(s.Fill), s.Padding(8, 16), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					iconBox(appUpdateInfoIcon)
					ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(3)).Children(func() {
						ui.Text("发现新版本 "+st.Info.Tag).Style(s.FontSize(16), s.FontWeight(s.Semibold))
						summary := "可直接下载安装"
						if st.Info.SizeBytes > 0 {
							summary = "安装包约 " + formatUpdateMB(st.Info.SizeBytes)
						}
						ui.Text(summary).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					})
				})
				if notes := takeRunes(plainUpdateNotes(st.Info.Notes), 400); notes != "" {
					ui.Text(notes).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.MaxLines(5))
				}
			})
			if !st.Info.Unverified {
				row("下载更新", "下载完成后可直接安装", downloadIcon, nil, session.download)
			}
			row("前往下载页", "浏览器打开 Release 页面手动下载", appUpdateShareIcon, nil, session.openReleasePage)
		case "downloading":
			ui.Column().Style(s.Width(s.Fill), s.Padding(8, 16), s.Gap(8)).Children(func() {
				appUpdateProgress(st)
			})
			row("取消下载", "", appUpdateCloseIcon, nil, session.cancelDownload)
		case "ready":
			row("安装更新", st.Info.AssetName+"（"+formatUpdateMB(appUpdateReadyBytes(st))+"）已就绪", appUpdateCheckIcon,
				func() bool { return session.installing.Get() }, session.install)
			row("重新下载", "", downloadIcon, func() bool { return session.installing.Get() }, session.redownload)
		}
	})
	ui.Dynamic(func() { chartMessage(session.state.Get().Status) })
}

func appUpdateProgress(st appUpdateState) {
	text := appUpdateDownloadText(st.Bytes, st.Total)
	if st.Speed > 0 {
		text += fmt.Sprintf(" · %.0f KB/s", float64(st.Speed)/1024)
	}
	ui.Text(text).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	fraction := float64(0)
	if st.Total > 0 {
		fraction = min(1, float64(st.Bytes)/float64(st.Total))
	}
	ui.ProgressBar(func() float64 { return fraction }).Style(s.Width(s.Fill))
}

func (s *appUpdateSession) check() {
	if s.state.Peek().Stage != "idle" {
		return
	}
	s.set(func(st *appUpdateState) {
		st.Stage = "checking"
		st.Status = ""
	})
	go func() {
		request, stop := context.WithTimeout(s.ctx, 50*time.Second)
		defer stop()
		var info appUpdateInfo
		err := call(request, appUpdatePath, map[string]bool{"check": true}, &info)
		mygo.RunOnMain(func() {
			if s.ctx.Err() != nil {
				return
			}
			if err != nil {
				s.set(func(st *appUpdateState) {
					st.Stage = "idle"
					st.Status = "检查更新失败，请稍后重试"
				})
				return
			}
			if info.Tag == "" {
				s.set(func(st *appUpdateState) {
					st.Stage = "idle"
					if st.Info.Version == "" {
						st.Info.Version = info.Version
					}
					st.Status = "已是最新版本"
				})
				return
			}
			if info.Version == "" {
				info.Version = s.state.Peek().Info.Version
			}
			s.set(func(st *appUpdateState) {
				st.Stage = "available"
				st.Info = info
				st.Bytes, st.Total = 0, 0
				st.Status = ""
			})
		})
	}()
}

func (s *appUpdateSession) openReleasePage() {
	page := s.state.Peek().Info.ReleasePage
	if page == "" {
		return
	}
	if err := mygo.Shell.OpenExternal(page); err != nil {
		s.set(func(st *appUpdateState) { st.Status = "无法打开发布页" })
	}
}

func (s *appUpdateSession) download() {
	st := s.state.Peek()
	if st.Stage != "available" || st.Info.Tag == "" {
		return
	}
	s.startDownload(st.Info.Tag, "download")
}

func (s *appUpdateSession) redownload() {
	st := s.state.Peek()
	if st.Stage != "ready" || st.Info.Tag == "" || s.installing.Get() {
		return
	}
	s.startDownload(st.Info.Tag, "redownload")
}

func (s *appUpdateSession) startDownload(tag, action string) {
	s.downloadSeq++
	seq := s.downloadSeq
	s.set(func(st *appUpdateState) {
		st.Stage = "downloading"
		st.Bytes, st.Total = 0, 0
		st.Status = ""
	})
	go s.downloadLoop(seq, tag, action)
}

func (s *appUpdateSession) downloadLoop(seq int, tag, action string) {
	for {
		request, stop := context.WithTimeout(s.ctx, 10*time.Second)
		var result updateDownloadProgress
		err := call(request, appUpdatePath, map[string]string{"action": action, "tag": tag}, &result)
		stop()
		finished := false
		mygo.RunOnMain(func() {
			if s.ctx.Err() != nil || s.downloadSeq != seq {
				finished = true
				return
			}
			if err != nil {
				finished = true
				s.set(func(st *appUpdateState) {
					if st.Info.Tag == tag {
						st.Stage = "available"
						st.Status = message(err)
					}
				})
				return
			}
			switch result.Phase {
			case "downloading":
				if result.Tag != tag {
					finished = true
					s.set(func(st *appUpdateState) {
						if st.Info.Tag == tag {
							st.Stage = "available"
						}
					})
					return
				}
				s.set(func(st *appUpdateState) {
					st.Stage = "downloading"
					st.Bytes, st.Total = result.Bytes, result.Total
					st.Speed = result.Speed
					st.Status = ""
				})
			case "ready":
				if result.Tag != tag {
					finished = true
					s.set(func(st *appUpdateState) { st.Stage = "available" })
					return
				}
				finished = true
				s.set(func(st *appUpdateState) {
					st.Stage = "ready"
					st.Bytes, st.Total = result.Bytes, result.Total
					st.Status = ""
				})
			case "failed":
				finished = true
				s.set(func(st *appUpdateState) {
					st.Stage = "available"
					st.Status = "下载失败，请重试"
				})
			case "cancelled":
				finished = true
				s.set(func(st *appUpdateState) { st.Stage = "available" })
			default:
				finished = true
				s.set(func(st *appUpdateState) {
					if st.Info.Tag == tag {
						st.Stage = "available"
					}
				})
			}
		})
		if finished {
			return
		}
		select {
		case <-s.ctx.Done():
			return
		case <-time.After(750 * time.Millisecond):
		}
		action = "status"
	}
}

func (s *appUpdateSession) cancelDownload() {
	st := s.state.Peek()
	if st.Stage != "downloading" {
		return
	}
	s.downloadSeq++
	s.set(func(st *appUpdateState) {
		st.Stage = "available"
		st.Status = ""
	})
	tag := st.Info.Tag
	go func() {
		request, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		var result updateDownloadProgress
		_ = call(request, appUpdatePath, map[string]string{"action": "cancel", "tag": tag}, &result)
	}()
}

func (s *appUpdateSession) install() {
	st := s.state.Peek()
	if st.Stage != "ready" || st.Info.Tag == "" || s.installing.Get() {
		return
	}
	s.installing.Set(true)
	s.set(func(st *appUpdateState) { st.Status = "" })
	tag := st.Info.Tag
	go func() {
		request, stop := context.WithTimeout(s.ctx, 2*time.Minute)
		defer stop()
		var result updateDownloadProgress
		err := call(request, appUpdatePath, map[string]string{"action": "install", "tag": tag}, &result)
		mygo.RunOnMain(func() {
			if s.ctx.Err() != nil {
				return
			}
			s.installing.Set(false)
			if err != nil {
				s.set(func(st *appUpdateState) { st.Status = message(err) })
				return
			}
			s.set(func(st *appUpdateState) { st.Status = result.Message })
		})
	}()
}

func (s *screen) checkStartupUpdate(ctx context.Context) {
	request, stop := context.WithTimeout(ctx, 50*time.Second)
	defer stop()
	var info appUpdateInfo
	if err := call(request, appUpdatePath, map[string]bool{"check": true, "startup": true}, &info); err != nil {
		log.Printf("启动更新检查失败：%v", err)
		return
	}
	if info.Tag == "" || info.Background {
		return
	}
	mygo.RunOnMain(func() {
		if ctx.Err() == nil {
			s.startupUpdate.Set(&info)
		}
	})
}

func startupUpdateDialog(update *ui.Signal[*appUpdateInfo]) {
	ui.DynamicOn(update.Get, func(info *appUpdateInfo) {
		if info == nil {
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		session := newAppUpdateSession(ctx, appUpdateState{Stage: "available", Info: *info})
		ui.OnCleanup(func() {
			session.cancelDownload()
			cancel()
		})
		open := ui.NewSignal(true)
		ui.Watch(open.Get, func(visible, _ bool) {
			if visible {
				return
			}
			if session.state.Peek().Stage == "downloading" {
				session.cancelDownload()
				open.Set(true)
				return
			}
			update.Set(nil)
		})
		view := ui.Current()
		notifiedReady := false
		ui.Watch(func() string { return session.state.Get().Stage }, func(stage, _ string) {
			if stage == "ready" {
				if !notifiedReady {
					notifiedReady = true
					view.Toast("下载完成，点击安装")
				}
			} else {
				notifiedReady = false
			}
		})
		ui.Dialog(open, func(panel ui.Element) {
			panel.Label("应用更新").Style(s.Width(s.Fill), s.MaxWidth(440), s.Padding(24), s.Radius(24), s.Gap(12)).Children(func() {
				ui.Dynamic(func() {
					st := session.state.Get()
					switch st.Stage {
					case "downloading":
						ui.Text("正在下载更新").Style(s.FontSize(18), s.FontWeight(s.Semibold))
						appUpdateProgress(st)
						ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
							ui.PrimaryButton("取消下载").OnClick(session.cancelDownload)
						})
					case "ready":
						ui.Text("更新包已就绪").Style(s.FontSize(18), s.FontWeight(s.Semibold))
						ui.Text(st.Info.AssetName).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
						ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
							buttonSize := s.Of(s.Width(0), s.Grow(1), s.Height(44))
							ui.Button("稍后").Style(buttonSize).OnClick(func() { update.Set(nil) })
							ui.PrimaryButton("立即安装").Style(buttonSize).Disabled(session.installing.Get).OnClick(session.install)
						})
					default:
						ui.Text("发现新版本 "+st.Info.Tag).Style(s.FontSize(18), s.FontWeight(s.Semibold))
						ui.Text("安装包 "+formatUpdateMB(st.Info.SizeBytes)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
						notes := takeRunes(plainUpdateNotes(st.Info.Notes), 1500)
						if notes == "" {
							ui.Text("暂无更新日志，可前往下载页查看。").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
						} else {
							ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(200)).Children(func() {
								ui.Text(notes).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
							})
						}
						ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
							ui.Button("稍后再说").Style(s.Width(0), s.Grow(1), s.Height(44)).OnClick(func() { update.Set(nil) })
							if st.Info.Unverified {
								ui.PrimaryButton("打开发布页").Style(s.Width(0), s.Grow(1), s.Height(44)).OnClick(session.openReleasePage)
							} else {
								ui.PrimaryButton("立即更新").Style(s.Width(0), s.Grow(1), s.Height(44)).OnClick(session.download)
							}
						})
					}
				})
				ui.Dynamic(func() { chartMessage(session.state.Get().Status) })
			})
		})
	})
}
