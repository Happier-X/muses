package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"reflect"
	"strings"
	"testing"
)

func TestDownloadStatusBindings(t *testing.T) {
	model := renderModels()["model.download"].String()
	count := 0
	for _, spec := range contract.Models {
		if _, ok := spec.Value.(contract.DownloadStatus); !ok {
			continue
		}
		for _, option := range spec.Options {
			count++
			s := contract.DownloadStatus(option.Name)
			if s.Label() == "" {
				t.Errorf("下载状态 %s 缺少文案", s)
			}
			want := fmt.Sprintf("    %s(%q, %t),", s, s.Label(), s.Active())
			if !strings.Contains(model, want) {
				t.Errorf("安卓宿主状态与 Go 不一致，缺少 %s", want)
			}
		}
	}
	if count == 0 {
		t.Fatal("未生成下载状态")
	}
}

func TestPlaybackModePersistence(t *testing.T) {
	_, config, ok := strings.Cut(renderMedia(), "val config = events.contains(")
	if !ok {
		t.Fatal("缺少播放模式变化的事件判断")
	}
	config, _, _ = strings.Cut(config, "\n")
	service := platformSources[false]["PlaybackService.kt"]
	for _, event := range []string{"SHUFFLE_MODE_ENABLED_CHANGED", "REPEAT_MODE_CHANGED"} {
		if !strings.Contains(config, "EVENT_"+event) {
			t.Fatalf("缺少播放模式事件 %s", event)
		}
	}
	for _, call := range []string{
		"if (plan.config) saveConfigIfChanged(player)",
		"playbackStateRepository.writeConfig(config)",
		"playbackStateRepository.saveTimeline(ids, player.currentMediaItem?.mediaId,",
		"player.currentMediaItemIndex, player.currentPosition, config)",
	} {
		if !strings.Contains(service, call) {
			t.Fatalf("播放服务未接入模式保存逻辑 %s", call)
		}
	}
}

func TestBindings(t *testing.T) {
	text := string(render(contract.Methods))
	for _, m := range contract.Methods {
		if m.Stage == "taskFlow" && m.Result == reflect.TypeFor[contract.DownloadTask]() {
			if strings.Contains(text, "fun "+m.Name+"(") || !strings.Contains(transitions(), m.ID()) {
				t.Fatal(m.Name)
			}
			continue
		}
		if strings.Count(text, "fun "+m.Name+"(") != 1 {
			t.Fatal(m.Name)
		}
	}
	files := renderModels()
	for _, m := range contract.Models {
		name := reflect.TypeOf(m.Value).Name()
		if !strings.Contains(files[m.Package].String(), "class "+name) {
			t.Fatal(name)
		}
	}
	for _, s := range contract.Settings {
		if s.Property != "" && !strings.Contains(string(renderSettings()), "val "+s.Property+" =") {
			t.Fatal(s.Key)
		}
	}
	for i, q := range contract.Qualities {
		if contract.QualityKeys()[i] != q.Key || contract.QualityLabel(q.Key) != q.Label || !strings.Contains(string(renderQualities()), q.Name+"(") {
			t.Fatal(q.Key)
		}
	}
}
func TestNativeRequestChannels(t *testing.T) {
	api := string(render(contract.Methods))
	for method, expected := range map[string][]string{
		"libraryPlayback":   {`nativeValue(exchange(nativeRequest("libraryRepository", "playback", checked = true)`, `put("ids", collectionArgument(ids))`, `put("online", collectionArgument(online))`, `put("restore", restore)`},
		"embedDownloadTags": {"it.size <= GoMetadata.limit", "?.let { nativeValue"},
		"queueExecution":    {"it.size <= 1048576", "?.let { nativeValue"},
		"probe":             {"send(nativeRequest(", "singleOrNull() == 1.toByte()"},
		"listenOnline":      {`send(nativeRequest("listening", "online", key = "action")`},
		"transferStart":     {`nativeRequest("transferAudio", "start", key = "action")`, `if (validator != null) put("validator", validator)`},
		"libraryVisible":    {`nativeRequest("libraryRepository", "visible", checked = true))`},
		"scriptsPoll":       {`if (step != null) put("step", step)`, `if (now != null) put("now", now)`},
		"listenEvent":       {`nativeRequest("listening") {`, `put("action", action)`},
	} {
		_, body, ok := strings.Cut(api, "fun "+method+"(")
		body, _, _ = strings.Cut(body, "\n    fun ")
		body, _, _ = strings.Cut(body, "\n    suspend fun ")
		for _, fragment := range expected {
			if !ok || !strings.Contains(body, fragment) {
				t.Fatalf("%s 缺少 %s", method, fragment)
			}
		}
	}
}

func TestRejectReservedFields(t *testing.T) {
	for _, key := range []string{"op", "action", "stage", "cmd"} {
		t.Run(key, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("命令字段冲突")
				}
			}()
			render([]contract.Method{{Name: "test", Stage: "stage", Command: "cmd", Fields: key + ":s"}})
		})
	}
}
