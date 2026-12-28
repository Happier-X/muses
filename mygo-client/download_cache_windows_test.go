package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"muses/mygo-client/internal/contract"
)

func TestCacheWorkflow(t *testing.T) {
	for _, written := range []bool{true, false} {
		t.Run(fmt.Sprint(written), func(t *testing.T) {
			part := downloadAudioFixture(t)
			dir := filepath.Dir(part)
			audio := filepath.Join(dir, "样本.m4a")
			original := bytes.Repeat([]byte("原始音频"), 100000)
			save := func(name string, data []byte) {
				if err := os.WriteFile(name, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			check := func(name string, want []byte) {
				b, err := os.ReadFile(name)
				if err != nil || !bytes.Equal(b, want) {
					t.Fatal("文件内容不符", name, err)
				}
			}
			save(part, original)
			save(audio, []byte("旧缓存"))
			save(filepath.Join(dir, "其他文件"), []byte("保留"))
			req := downloadFileRequest{ID: "test-audio", Name: filepath.Base(audio), Cmd: "cacheStage"}
			invoke := func(req downloadFileRequest, dst any) {
				b, _ := json.Marshal(req)
				reply := new(downloadScheduler).reply(t.Context(), b)
				var result struct{ Value json.RawMessage }
				if json.Unmarshal(reply, &result) != nil || json.Unmarshal(result.Value, dst) != nil {
					t.Fatal(string(reply))
				}
			}
			invoke(req, &req.Stage)
			previous := filepath.Join(dir, req.Stage)
			invoke(req, &req.Stage)
			if _, err := os.Stat(previous); !os.IsNotExist(err) {
				t.Fatal("中断留下的编辑副本未回收")
			}
			edit := filepath.Join(dir, req.Stage)
			check(edit, original)
			check(audio, []byte("旧缓存"))
			edited := []byte("标签编辑结果")
			save(edit, edited)
			req.Cmd = "cacheFinish"
			req.Written = written
			var result contract.CacheResult
			invoke(req, &result)
			expected := original
			if written {
				expected = edited
			}
			if result.Hash == nil || *result.Hash != fmt.Sprintf("%x", sha256.Sum256(expected)) || (result.Warning != nil) == written {
				t.Fatal(result)
			}
			check(audio, expected)
			check(part, original)
			if _, err := os.Stat(edit); !os.IsNotExist(err) {
				t.Fatal("编辑副本残留")
			}
			req.Cmd = "cacheClean"
			var ok bool
			req.Event = "part"
			invoke(req, &ok)
			if !ok {
				t.Fatal("未清理分片")
			}
			if _, err := os.Stat(part); !os.IsNotExist(err) {
				t.Fatal("分片残留")
			}
			check(audio, expected)
			save(filepath.Join(dir, "audio.fallback"), original)
			req.Event = "complete"
			for range 2 {
				invoke(req, &ok)
				if !ok {
					t.Fatal("未清理缓存")
				}
			}
			check(filepath.Join(dir, "其他文件"), []byte("保留"))
			for _, name := range []string{audio, filepath.Join(dir, "audio.fallback")} {
				if _, err := os.Stat(name); !os.IsNotExist(err) {
					t.Fatal(name)
				}
			}
		})
	}
}

func TestCacheRecoveryBoundaries(t *testing.T) {
	part := downloadAudioFixture(t)
	dir := filepath.Dir(part)
	audio := filepath.Join(dir, "样本.wav")
	for _, p := range []string{part, audio} {
		if err := os.WriteFile(p, []byte("保留"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	req := downloadFileRequest{ID: "test-audio", Cmd: "cacheStage", Name: filepath.Base(audio)}
	for _, invalid := range []string{"../其他.wav", "audio.part", "audio.fallback", "索引.json", "其他.wav:流"} {
		bad := req
		bad.Name = invalid
		if _, err := downloadCache(t.Context(), bad); err == nil {
			t.Fatal(invalid)
		}
	}
	value, err := downloadCache(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	req.Stage = value.(string)
	req.Cmd = "cacheFinish"
	req.Written = true
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = downloadCache(ctx, req); err == nil {
		t.Fatal("取消未生效")
	}
	if err = os.Truncate(filepath.Join(dir, req.Stage), 0); err != nil {
		t.Fatal(err)
	}
	if _, err = downloadCache(t.Context(), req); err == nil {
		t.Fatal("空文件覆盖缓存")
	}
	req.Cmd = "cacheClean"
	req.Event = "abort"
	if ok, _ := downloadCache(t.Context(), req); ok != false {
		t.Fatal("误删正式缓存")
	}
	req.Name = req.Stage
	if ok, _ := downloadCache(t.Context(), req); ok != true {
		t.Fatal("未清理编辑副本")
	}
	for _, p := range []string{part, audio} {
		b, err := os.ReadFile(p)
		if err != nil || string(b) != "保留" {
			t.Fatal(p, err)
		}
	}
}
