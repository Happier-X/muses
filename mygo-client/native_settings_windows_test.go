package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func withoutEngine(t *testing.T) {
	t.Helper()
	old, ensure := local, ensureEngineFn
	t.Cleanup(func() { local, ensureEngineFn = old, ensure })
	fail := errors.New("不应启动 Windows 配套引擎")
	ensureEngineFn = func(context.Context) error { t.Error(fail); return fail }
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		t.Error("不应调用引擎", r.URL.Path)
		return nil, fail
	})}
}

func TestWindowsRecommendationsWithoutEngine(t *testing.T) {
	testRoomLibrary(t)
	withoutEngine(t)
	checkRecommendations(t, t.Context(), resolvePlaybackQueue)
}

func TestWindowsSettingsMigration(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	withoutEngine(t)
	ctx := t.Context()
	key := []byte("test-only-old-key")
	protected, err := protectUserData(key)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := (recommendationPool{Feedback: []recommendationFeedback{{Name: "已反馈"}}}).encode()
	if err != nil {
		t.Fatal(err)
	}
	writePersonal(t, map[string]any{
		"ai_base_url": "https://example.invalid/v1", "ai_model": "旧模型", "credential.ai-recommend": protected,
		poolKey: raw, "desktop_lyrics_enabled": true, "desktop_lyrics_color": 0xff112233,
		"mini_player_lyrics_enabled": true, "builtin_lx_sources_enabled": false,
	})
	legacy := filepath.Join(appDataDirectory(), "muses_settings.preferences_pb")
	before, err := os.ReadFile(legacy)
	if err != nil {
		t.Fatal(err)
	}
	status, err := builtinLxStatus(ctx, nil)
	if err != nil || status.Enabled {
		t.Fatal(status, err)
	}
	cfg, err := loadRecommendationConfig(ctx, aiSettings)
	if err != nil || !cfg.HasKey || cfg.APIKey != "" || cfg.Model != "旧模型" {
		t.Fatal("旧配置摘要异常", err)
	}
	cfg.Model = "新模型"
	saved, err := saveAI(ctx, cfg, false)
	if err != nil || !saved.HasKey || saved.APIKey != "" {
		t.Fatal("配置保存异常", err)
	}
	file, err := os.ReadFile(recommendationConfigPath())
	if err != nil || bytes.Contains(file, key) || bytes.Contains(file, []byte(cfg.BaseURL)) {
		t.Fatal("配置未受保护", err)
	}
	full, err := aiConfigured(ctx)
	if err != nil || full.Model != "新模型" || full.APIKey != string(key) {
		t.Fatal("重新打开时未恢复完整配置", err)
	}
	if _, err := aiEndpoint(ctx, "https://other.invalid", ""); err == nil {
		t.Fatal("不能跨地址复用密钥")
	}
	pool, err := editPool(ctx, func(p *recommendationPool) bool { p.respond("新反馈", "歌手", true); return true })
	if err != nil || len(pool.Feedback) != 2 {
		t.Fatal("推荐反馈迁移异常", err)
	}
	if ok, err := storePool(ctx, raw, raw); err != nil || ok {
		t.Fatal("过期快照覆盖了新反馈", err)
	}
	var group sync.WaitGroup
	for name, value := range map[string]any{"desktopLocked": true, "desktopFontSize": 64} {
		group.Go(func() {
			if err := writePlaybackSetting(ctx, name, value); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	var prefs playbackSettings
	if err := readPlaybackSettings(ctx, &prefs); err != nil || !prefs.DesktopLocked || !prefs.DesktopLyrics || prefs.DesktopFontSize != 40 || prefs.DesktopColor != 0xff112233 || !prefs.MiniLyrics {
		t.Fatal(prefs, err)
	}
	if err := writePlaybackSetting(ctx, "desktopColor", -1); err == nil {
		t.Fatal("接受了无效颜色")
	}
	if err := writePlaybackSetting(ctx, "desktopColor", uint32(0xff556677)); err != nil {
		t.Fatal(err)
	}
	if err := writePlaybackSetting(ctx, "desktopLyrics", false); err != nil {
		t.Fatal(err)
	}
	if err := readPlaybackSettings(ctx, &prefs); err != nil || prefs.DesktopLyrics || prefs.DesktopColor != 0xff556677 {
		t.Fatal(prefs, err)
	}
	if after, err := os.ReadFile(legacy); err != nil || !bytes.Equal(before, after) {
		t.Fatal("旧设置文件被改写")
	}
}

func TestWindowsSettingsCorruptionAndCancellation(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	withoutEngine(t)
	ctx := t.Context()
	writePersonal(t, map[string]any{"mini_player_lyrics_enabled": true, "desktop_lyrics_enabled": true, "ai_model": "旧模型"})
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := storeRecommendationConfig(cancelled, recommendationConfig{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := storePool(cancelled, "", "{}"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := writePlaybackSetting(cancelled, "desktopLocked", true); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	paths := []string{desktopLyricsPath(), recommendationConfigPath(), recommendationPoolPath()}
	for _, path := range paths {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(path, err)
		}
		if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var prefs playbackSettings
	if err := readPlaybackSettings(ctx, &prefs); err != nil || !prefs.MiniLyrics || !prefs.DesktopLyrics {
		t.Fatal(prefs, err)
	}
	if err := writePlaybackSetting(ctx, "desktopLocked", true); err == nil {
		t.Fatal("覆盖了损坏的歌词设置")
	}
	if _, err := loadRecommendationConfig(ctx, aiEditor); err == nil {
		t.Fatal("不应回退到旧服务")
	}
	if _, err := editPool(ctx, func(*recommendationPool) bool { return true }); err == nil {
		t.Fatal("覆盖了损坏的推荐记录")
	}
	for _, path := range paths {
		if raw, err := os.ReadFile(path); err != nil || string(raw) != "{" {
			t.Fatal(path, err)
		}
	}
}
