package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// 由 TestExploreEngine 在隔离的应用目录中调用。模型和音乐平台均使用本机测试数据。
func checkRecommendationEngine(t *testing.T, ctx context.Context) {
	t.Helper()
	if err := withLibrary(ctx, true, func(tx *sql.Tx) error {
		return upsertSong(ctx, tx, songRow{ID: "rec-local", Title: "已有", Artist: optionalText("本地艺人"), Path: "private-file-never-exported", SourceID: "local", SourceType: "LOCAL"})
	}); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" && r.Header.Get("Authorization") == "Bearer mock-local-key" {
			fmt.Fprint(w, `{"data":[{"id":"local-test"}]}`)
			return
		}
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer mock-local-key" {
			t.Error("推荐接口配置错误")
			w.WriteHeader(400)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(string(raw), "连通性测试助手") {
			fmt.Fprint(w, `{"choices":[{"message":{"content":"正常"}}]}`)
			return
		}
		if strings.Contains(string(raw), "音乐标签候选审核助手") {
			if !strings.Contains(string(raw), "text-0") || strings.Contains(string(raw), "mock-local-key") {
				t.Error("审核输入异常")
			}
			json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `{"text":{"candidateId":"text-0","confidence":"high","reason":"标题相同"}}`}}}})
			return
		}
		if !strings.Contains(string(raw), "本地艺人") || strings.Contains(string(raw), "private-file-never-exported") || strings.Contains(string(raw), "mock-local-key") {
			t.Error("画像字段异常")
		}
		n := calls.Add(1)
		content := fmt.Sprintf(`[{"name":"已有","artist":"本地艺人"},{"name":"发现%d","artist":"新人%d","reason":"相近"}]`, n, n)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": content}}}})
	}))
	defer server.Close()
	cfg := recommendationConfig{BaseURL: server.URL + "/v1/", Model: " local-test ", APIKey: "mock-local-key", ServiceName: "本地测试"}
	saved, err := saveAI(ctx, cfg, true)
	if err != nil || !saved.HasKey || saved.APIKey != "" || saved.TestStatus != "连接成功" || saved.Model != "local-test" {
		t.Fatal("保存或测试失败", err)
	}
	if _, err := aiEndpoint(ctx, server.URL+"/other", ""); err == nil {
		t.Fatal("修改服务地址后不应复用密钥")
	}
	models, err := aiModels(ctx, cfg.BaseURL, "")
	if err != nil || len(models) != 1 || models[0] != "local-test" {
		t.Fatal(models, err)
	}
	input := matchInput{Seq: 8, Text: []matchText{{matchFields: matchFields{Title: "已有"}}}}
	choice, err := input.resolve(ctx)
	if err != nil || choice.TextIndex == nil || *choice.TextIndex != 0 || choice.LyricsIndex != nil {
		t.Fatal(choice, err)
	}
	var looked atomic.Int32
	status, err := fillRecommendations(ctx, func(request context.Context, platform, term string) ([]catalogSong, error) {
		if platform != "wy" || strings.Contains(term, "已有") {
			t.Errorf("请求了不需要的候选 %s", term)
		}
		i := looked.Add(1)
		track := recFixture(fmt.Sprintf("发现%d", i), fmt.Sprintf("新人%d", i)).catalogSong
		track.SongID = fmt.Sprint(900 + i)
		track.MusicInfoJSON = fmt.Sprintf(`{"id":"%s","catalogQuality":"HQ"}`, track.SongID)
		if i == 2 {
			if err := dismissRecommendation(request, "online:wy:901"); err != nil {
				t.Error(err)
			}
		}
		return []catalogSong{track}, nil
	})
	if err != nil || calls.Load() != 3 || looked.Load() != 3 {
		t.Fatal(status, err, calls.Load(), looked.Load())
	}
	var stale struct{ Saved bool }
	if err := call(ctx, "/explore/recommendations-store", map[string]string{"previous": "", "snapshot": "stale"}, &stale); err != nil || stale.Saved {
		t.Fatal("过期推荐写入未被拒绝", err)
	}
	preview, err := recommendationList(ctx, true)
	if err != nil || len(preview.Songs) != 2 {
		t.Fatal(preview, err)
	}
	list, err := recommendationList(ctx, false)
	if err != nil || list.PageID == "" || len(list.Songs) != 2 || list.Songs[0].ID != "online:wy:902" || list.Songs[0].QualityLabel != "HQ" || list.Reasons["online:wy:903"] != "相近" {
		t.Fatal(list, err)
	}
	var queue struct{ Queue []string }
	if err := call(ctx, "/library/playback-queue", map[string]string{"scope": "search", "songId": list.Songs[1].ID, "pageId": list.PageID}, &queue); err != nil || len(queue.Queue) != 2 || queue.Queue[0] != list.Songs[0].ID {
		t.Fatal(queue, err)
	}
	pool, err := loadPool(ctx)
	if err != nil || len(pool.Feedback) != 1 || pool.Feedback[0].Name != "发现1" || pool.Feedback[0].Liked {
		t.Fatal(pool, err)
	}
}

func TestRecommendationProfileFromLocalData(t *testing.T) {
	db, _ := testRoomLibrary(t)
	if _, err := db.Exec("UPDATE songs SET artist='演唱者',albumTitle='专辑' WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	writePersonal(t, map[string]any{
		"download_queue_v1": `[{"track":{"title":"已下载","artist":"甲"},"status":"COMPLETED"},{"track":{"title":"未完成","artist":"乙"},"status":"FAILED"}]`,
		"play_stats":        `{"songs":{"a":{"playCount":3,"title":"旧歌名","subtitle":"旧艺人 - 旧专辑"}}}`,
	})
	profile, downloads, err := readRecProfile(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if profile.count != 3 || profile.weights["演唱者"] == 0 || profile.weights["旧艺人"] != 0 || profile.owned.contains(recID("失效", ""), false) {
		t.Fatal(profile)
	}
	var pool recommendationPool
	pool.update(recommendationSnapshot{}, profile, downloads)
	if len(pool.Feedback) != 1 || pool.Feedback[0].Name != "已下载" || !pool.Feedback[0].Liked {
		t.Fatal(pool)
	}
}
