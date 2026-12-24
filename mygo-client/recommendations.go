package main

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func recommendationPreview(router *ui.Router) {
	result := ui.NewAsync(func() string { return "/explore/recommendations-preview" }, func(ctx context.Context, path string) ([3]string, error) {
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		var data struct{ CoverIDs []string }
		var ids [3]string
		if call(ctx, path, nil, &data) == nil {
			copy(ids[:], data.CoverIDs)
		}
		return ids, nil
	})
	covers := ui.NewSignal([3]string{})
	ui.Watch(result.Get, func(ids, _ [3]string) { covers.Set(ids) })

	ui.Button("").Label("猜你喜欢，查看推荐").Style(flatControl(), s.Width(s.Fill), s.MinHeight(132), s.Padding(12, 12, 12, 20),
		s.Radius(20), s.Overflow(s.Clip), s.Background(s.Palette.Surface)).OnClick(func() {
		router.Push("/recommendations")
	}).Children(func() {
		front := exploreArtwork(func() string { return covers.Get()[0] })
		exploreCoverBackground(front.Get)
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(6)).Children(func() {
				ui.Text("猜你喜欢").Style(s.FontSize(20), s.FontWeight(s.Semibold))
				ui.Text("发现下一首喜欢的歌").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(2))
				ui.Row().Style(s.Align(s.Center), s.PaddingTop(2)).Children(func() {
					ui.Text("查看推荐").Style(s.FontSize(11), s.TextColor(s.Palette.Accent))
					ui.Icon(chevronRightIcon).Style(s.FontSize(14), s.TextColor(s.Palette.Accent))
				})
			})
			window := ui.Current().Size()
			ui.Box().Hidden(func() bool { return window.Get().Width < 280 }).
				Style(s.Width(124), s.Height(108), s.Shrink(0)).Children(func() {
				right := exploreArtwork(func() string { return covers.Get()[2] })
				left := exploreArtwork(func() string { return covers.Get()[1] })
				recommendationCover(right.Get, 44, 20, 10)
				recommendationCover(left.Get, 0, 20, -10)
				recommendationCover(front.Get, 22, 10, 0)
			})
		})
	})
}

func recommendationCover(artwork func() *ui.Bitmap, x, y, angle float32) {
	artworkTile(artwork, "♪", 12, ui.Cover, s.Position(s.Absolute), s.Left(x), s.Top(y), s.Size(76),
		s.Rotate(angle), s.Shadow(s.BoxShadow{Blur: 4, Color: s.RGBA(0, 0, 0, .2)}))
}

type recommendedSongs struct {
	PageID  string
	Songs   []song
	Reasons map[string]string
}

type recommendationConfig struct {
	BaseURL, Model, ServiceName, TestStatus string
	APIKey                                  string
	HasKey                                  bool
}

func loadRecommendationConfig(ctx context.Context, path string) (recommendationConfig, error) {
	var data recommendationConfig
	err := call(ctx, path, nil, &data)
	return data, err
}

func (v *screen) recommendationScreen(router *ui.Router, scroll *ui.ScrollState) {
	ctx, stop := context.WithCancel(context.Background())
	ui.OnCleanup(stop)
	reload := ui.NewSignal(0)
	working := ui.NewSignal(false)
	status := ui.NewSignal("")
	run := func(path string, body any, timeout time.Duration, pending string, onSuccess func()) {
		if working.Get() {
			return
		}
		working.Set(true)
		status.Set(pending)
		go func() {
			request, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			var result struct{ Message string }
			err := call(request, path, body, &result)
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				working.Set(false)
				if err != nil {
					status.Set(err.Error())
				} else {
					status.Set(result.Message)
				}
				reload.Set(reload.Get() + 1)
				if err == nil && onSuccess != nil && router.Path() == "/recommendations" {
					onSuccess()
				}
			})
		}()
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Button("返回").Style(flatControl()).OnClick(router.Back)
		ui.Text("猜你喜欢").Style(s.Grow(1), s.FontSize(18), s.FontWeight(s.Semibold))
	})
	ui.Dynamic(func() { chartMessage(status.Get()) })
	ui.DynamicOn(func() bool { return router.Path() == "/recommendations" }, func(visible bool) {
		if !visible {
			return
		}
		configured := ui.NewSignal(false)
		type configurationState struct{ ready, unavailable bool }
		config := ui.NewAsync(func() string { return "/explore/recommendations-settings" }, func(ctx context.Context, path string) (configurationState, error) {
			request, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			data, err := loadRecommendationConfig(request, path)
			ready := err == nil && data.HasKey && strings.TrimSpace(data.BaseURL) != "" && strings.TrimSpace(data.Model) != ""
			return configurationState{ready: ready, unavailable: err != nil}, nil
		})
		ui.Watch(config.Get, func(state, _ configurationState) { configured.Set(state.ready || state.unavailable) })
		refreshing := ui.NewSignal(false)
		refillStarted := ui.NewSignal(false)
		refill := func() {
			if working.Get() {
				return
			}
			refillStarted.Set(true)
			refreshing.Set(true)
			run("/explore/recommendations-refill", struct{}{}, 185*time.Second, "正在补充推荐…", nil)
		}

		type loadResult struct {
			data recommendedSongs
			err  string
		}
		page := ui.NewSignalFunc(recommendedSongs{}, nil)
		liked := v.onlineLikedSongs(func() string { return page.Get().PageID })
		loaded := ui.NewSignal(false)
		loadError := ui.NewSignal("")
		result := ui.NewAsync(reload.Get, func(ctx context.Context, _ int) (loadResult, error) {
			request, cancel := context.WithTimeout(ctx, 25*time.Second)
			defer cancel()
			var raw struct {
				PageID  string
				Songs   []catalogSong
				Reasons map[string]string
			}
			err := call(request, "/explore/recommendations", nil, &raw)
			data := recommendedSongs{PageID: raw.PageID, Songs: appendCatalog(nil, raw.Songs), Reasons: raw.Reasons}
			return loadResult{data, message(err)}, nil
		})
		ui.WatchFunc(result.Get, func(next, _ loadResult) {
			loadError.Set(next.err)
			if next.err == "" {
				page.Set(next.data)
			}
			loaded.Set(true)
			if !working.Get() {
				refreshing.Set(false)
			}
		}, nil)
		refresh := func() {
			if working.Get() {
				return
			}
			if config.Get().ready {
				refill()
				return
			}
			refreshing.Set(true)
			reload.Set(reload.Get() + 1)
		}
		ui.Watch(func() bool {
			return config.Get().ready && loaded.Get() && loadError.Get() == "" && !working.Get() && !refillStarted.Get()
		}, func(ready, _ bool) {
			if ready {
				refill()
			}
		})
		configCard := func(description string) {
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, 12)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.Padding(14, 16),
					s.Radius(16), s.Background(s.Palette.Surface)).Children(func() {
					ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(5)).Children(func() {
						ui.Text("配置 AI 服务").Style(s.FontSize(15), s.FontWeight(s.Semibold))
						ui.Text(description).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(2))
					})
					ui.Button("去配置").Style(flatControl(), s.Shrink(0)).OnClick(func() { router.Push("/recommendation-settings") })
				})
			})
		}
		ui.Dynamic(func() {
			data := page.Get()
			if len(data.Songs) == 0 {
				ui.ScrollView().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Direction(s.Vertical), s.Overflow(s.Scroll)).
					PullToRefresh(refreshing, refresh).Children(func() {
					ui.Dynamic(func() {
						switch {
						case !loaded.Get():
							chartMessage("正在加载推荐…")
						case !configured.Get():
							configCard("填写服务地址、模型和 API Key")
						case loadError.Get() != "":
							ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(24, 16), s.Gap(8)).Children(func() {
								ui.Text(loadError).Style(s.TextColor(s.Palette.TextMuted), s.MaxLines(3))
								ui.Button("重试").Style(flatControl()).Disabled(refreshing.Get).OnClick(refresh)
							})
						default:
							ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(24, 16), s.Gap(8)).Children(func() {
								ui.Text("暂时没有合适的推荐").Style(s.TextColor(s.Palette.TextMuted))
								ui.Button("重试").Style(flatControl()).Disabled(refreshing.Get).OnClick(refresh)
							})
						}
					})
				})
				return
			}
			if !configured.Get() {
				configCard("配置完成后继续补充推荐")
			}
			if notice := loadError.Get(); notice != "" {
				ui.Column().Style(s.Width(s.Fill), s.Padding(0, 16), s.Gap(6)).Children(func() {
					chartMessage(notice)
					ui.Button("重试补齐").Style(flatControl()).Disabled(refreshing.Get).OnClick(refresh)
				})
			}
			ui.Row().Style(s.Width(s.Fill), s.Padding(0, 16), s.Align(s.Center)).Children(func() {
				ui.Button("").Label("随机播放推荐歌曲").Style(flatControl()).Disabled(v.busy.Get).OnClick(func() {
					track := data.Songs[rand.IntN(len(data.Songs))]
					v.send(command{path: "/player/play", body: recommendationPlayArgs(data.PageID, track.ID, "true")})
				}).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						ui.Icon(shuffleIcon).Style(s.FontSize(18))
						ui.Text(fmt.Sprintf("%d", len(data.Songs))).Style(s.FontSize(14), s.TextColor(s.Palette.Text))
					})
				})
			})
			v.songListWithJump(func() []song { return data.Songs }, func(track song) {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					subtitle := track.subtitle()
					if reason := data.Reasons[track.ID]; reason != "" {
						subtitle = strings.TrimPrefix(subtitle+" · "+reason, " · ")
					}
					ui.Box().Style(s.Grow(1), s.Width(0)).Children(func() {
						v.songRowWithDetails(track, subtitle, command{path: "/player/play", body: recommendationPlayArgs(data.PageID, track.ID, "false")},
							func() bool { return v.player.Get().SongID == track.ID }, false, func() bool { return liked(track.ID) }, "")
					})
					v.songActionButton(songActions{
						track: track, feedbackBusy: working.Get,
						dismissRecommendation: func() {
							run("/explore/recommendations-dismiss", map[string]string{"songId": track.ID}, 12*time.Second, "正在保存反馈…", func() {
								if config.Get().ready {
									refill()
								}
							})
						},
					})
				})
			}, scroll, func(list *ui.ListElement[song, string]) {
				list.PullToRefresh(refreshing, refresh)
			}, nil)
		})
	})
}

func recommendationPlayArgs(pageID, id, shuffle string) map[string]string {
	return map[string]string{"songId": id, "pageId": pageID, "scope": "search", "shuffle": shuffle}
}

func recommendationSettings(router *ui.Router, scroll *ui.ScrollState) {
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Button("返回").Style(flatControl()).OnClick(router.Back)
		ui.Text("AI 服务").Style(s.FontSize(18), s.FontWeight(s.Semibold))
	})
	ui.DynamicOn(func() bool { return router.Path() == "/recommendation-settings" }, func(visible bool) {
		if !visible {
			return
		}
		loadExplorePart("/explore/recommendations-editor", loadRecommendationConfig, func(initial recommendationConfig) {
			ctx, stop := context.WithCancel(context.Background())
			ui.OnCleanup(stop)
			name := ui.NewSignal(initial.ServiceName)
			address := ui.NewSignal(initial.BaseURL)
			model := ui.NewSignal(initial.Model)
			key := ui.NewSignal(initial.APIKey)
			hasKey := ui.NewSignal(initial.HasKey)
			saving := ui.NewSignal(false)
			fetching := ui.NewSignal(false)
			failure := ui.NewSignal("")
			modelChoices := ui.NewSignalFunc([]string(nil), nil)
			type modelConnection struct{ address, key string }
			ui.Watch(func() modelConnection { return modelConnection{strings.TrimSpace(address.Get()), key.Get()} }, func(_, _ modelConnection) {
				modelChoices.Set(nil)
			})
			fetchModels := func() {
				target, enteredKey := strings.TrimSpace(address.Peek()), key.Peek()
				if target == "" || (!hasKey.Peek() && strings.TrimSpace(enteredKey) == "") {
					failure.Set("请先填写服务地址与 API 密钥")
					return
				}
				fetching.Set(true)
				failure.Set("")
				go func() {
					request, cancel := context.WithTimeout(ctx, 15*time.Second)
					defer cancel()
					var result struct{ Models []string }
					err := call(request, "/explore/recommendations-models", map[string]string{"baseUrl": target, "apiKey": enteredKey}, &result)
					mygo.RunOnMain(func() {
						if ctx.Err() != nil {
							return
						}
						fetching.Set(false)
						if target != strings.TrimSpace(address.Peek()) || enteredKey != key.Peek() {
							return
						}
						if err != nil {
							failure.Set(err.Error())
							return
						}
						modelChoices.Set(result.Models)
						if len(result.Models) == 0 {
							failure.Set("该服务返回了空模型列表")
							return
						}
						if strings.TrimSpace(model.Peek()) == "" {
							model.Set(result.Models[0])
						}
						failure.Set(fmt.Sprintf("已获取 %d 个模型", len(result.Models)))
					})
				}()
			}
			blocked := func() bool { return saving.Get() || fetching.Get() }
			save := func(test bool) {
				if blocked() {
					return
				}
				switch {
				case strings.TrimSpace(address.Peek()) == "":
					failure.Set("请输入服务地址")
					return
				case strings.TrimSpace(model.Peek()) == "":
					failure.Set("请输入模型名称")
					return
				case !hasKey.Peek() && strings.TrimSpace(key.Peek()) == "":
					failure.Set("请输入 API 密钥")
					return
				}
				saving.Set(true)
				if test {
					failure.Set("正在测试连接…")
				} else {
					failure.Set("正在保存…")
				}
				body := map[string]any{
					"serviceName": name.Get(), "baseUrl": address.Get(), "model": model.Get(),
					"apiKey": key.Get(), "testConnection": test,
				}
				go func() {
					request, cancel := context.WithTimeout(ctx, 25*time.Second)
					defer cancel()
					var result recommendationConfig
					err := call(request, "/explore/recommendations-settings", body, &result)
					mygo.RunOnMain(func() {
						if ctx.Err() != nil {
							return
						}
						saving.Set(false)
						if err != nil {
							failure.Set(err.Error())
							return
						}
						name.Set(result.ServiceName)
						address.Set(result.BaseURL)
						model.Set(result.Model)
						hasKey.Set(result.HasKey)
						if test {
							failure.Set(result.TestStatus)
						} else {
							failure.Set("保存成功")
						}
					})
				}()
			}
			field := s.Of(s.Width(s.Fill), s.Height(44), s.Background(s.Palette.Surface), s.Radius(10))
			ui.Column().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Overflow(s.Scroll), s.Padding(0, 16), s.Gap(10)).TrackScroll(scroll).Children(func() {
				ui.Text("名称")
				ui.TextInput(name).ReadOnly(saving.Get).Label("名称").Style(field)
				ui.Text("服务地址")
				ui.TextInput(address).ReadOnly(saving.Get).Placeholder("https://服务地址/v1").Label("服务地址").Style(field)
				ui.Text("API 密钥")
				passwordInput(key, "API 密钥", func() string {
					if hasKey.Get() {
						return "已保存，留空继续使用"
					}
					return "输入 API 密钥"
				}, saving.Get, field)
				ui.Text("模型")
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.TextInput(model).ReadOnly(saving.Get).Label("模型").Style(field, s.Width(0), s.Grow(1))
					ui.Button(func() string {
						if fetching.Get() {
							return "获取中…"
						}
						return "获取模型"
					}).Style(flatControl(), s.Shrink(0)).Disabled(func() bool { return fetching.Get() || saving.Get() }).OnClick(fetchModels)
				})
				ui.Dynamic(func() {
					choices := modelChoices.Get()
					if len(choices) == 0 {
						return
					}
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8)).Children(func() {
						for _, choice := range choices {
							selected := func() bool { return model.Get() == choice }
							ui.Button("").Label(choice).Checked(selected).Disabled(saving.Get).
								Style(flatControl(), s.MaxWidth(s.Fill), s.Height(34), s.Padding(0, 14), s.Radius(17),
									s.Background(func() s.Color {
										if selected() {
											return s.Palette.Accent
										}
										return s.Palette.Surface
									})).OnClick(func() { model.Set(choice) }).Children(func() {
								ui.Text(choice).Style(s.FontSize(13), s.SingleLine(true), s.TextColor(func() s.Color {
									if selected() {
										return s.Palette.AccentText
									}
									return s.Palette.Text
								}))
							})
						}
					})
				})
				ui.Dynamic(func() { chartMessage(failure.Get()) })
				ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					ui.Button("测试连接").Style(flatControl(), s.Width(0), s.Grow(1), s.Height(42)).
						Disabled(blocked).OnClick(func() { save(true) })
					ui.PrimaryButton("保存").Style(s.Width(0), s.Grow(1), s.Height(42)).
						Disabled(blocked).OnClick(func() { save(false) })
				})
			})
		})
	})
}
