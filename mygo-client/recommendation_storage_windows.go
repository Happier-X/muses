package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"muses/mygo-client/internal/preferences"
)

func recommendationConfigPath() string {
	return filepath.Join(appDataDirectory(), "recommendation-service-v1.json")
}

// 地址和密钥作为一个整体保护，避免并发保存时读到另一项服务的密钥。
func loadRecommendationConfig(ctx context.Context, path string) (recommendationConfig, error) {
	var cfg recommendationConfig
	if err := ctx.Err(); err != nil {
		return cfg, err
	}
	invalid := errors.New("无法读取 AI 服务配置，已保留原文件")
	raw, err := os.ReadFile(recommendationConfigPath())
	switch {
	case errors.Is(err, os.ErrNotExist):
		const key = "credential.ai-recommend"
		p, err := preferences.Load(filepath.Join(appDataDirectory(), "muses_settings.preferences_pb"), "ai_service_name", "ai_base_url", "ai_model", key)
		if err != nil {
			return cfg, err
		}
		cfg.ServiceName, cfg.BaseURL, cfg.Model = p.String("ai_service_name"), p.String("ai_base_url"), p.String("ai_model")
		if secret := p.String(key); secret != "" {
			plain, err := openSavedSecret(secret, invalid)
			if err != nil {
				return recommendationConfig{}, err
			}
			cfg.APIKey = string(plain)
			clear(plain)
		}
	case err != nil:
		return cfg, err
	default:
		var protected string
		if json.Unmarshal(raw, &protected) != nil {
			return cfg, invalid
		}
		plain, err := openSavedSecret(protected, invalid)
		if err != nil {
			return cfg, err
		}
		defer clear(plain)
		if json.Unmarshal(plain, &cfg) != nil || cfg.APIKey == "" || cfg.Model == "" || cfg.BaseURL == "" {
			return recommendationConfig{}, invalid
		}
	}
	cfg.HasKey = strings.TrimSpace(cfg.APIKey) != ""
	if path != aiEditor {
		cfg.APIKey = ""
	}
	return cfg, nil
}

func storeRecommendationConfig(ctx context.Context, cfg recommendationConfig) (recommendationConfig, error) {
	if err := ctx.Err(); err != nil {
		return recommendationConfig{}, err
	}
	plain, err := json.Marshal(cfg)
	if err != nil {
		return recommendationConfig{}, err
	}
	defer clear(plain)
	protected, err := protectUserData(plain)
	if err != nil {
		return recommendationConfig{}, err
	}
	if err := ctx.Err(); err != nil {
		return recommendationConfig{}, err
	}
	if err := writePlayerFile(recommendationConfigPath(), protected); err != nil {
		return recommendationConfig{}, err
	}
	cfg.APIKey, cfg.HasKey = "", true
	return cfg, nil
}

func recommendationPoolPath() string {
	return filepath.Join(appDataDirectory(), "recommendations-v1.json")
}

func poolData(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	raw, err := os.ReadFile(recommendationPoolPath())
	if errors.Is(err, os.ErrNotExist) {
		return legacyPoolData(ctx)
	}
	if err == nil && len(raw) == 0 {
		return "", errors.New("推荐列表为空文件，已保留原记录")
	}
	return string(raw), err
}

// 生成候选可能耗时较长，只在核对版本和替换文件时持有跨进程锁。
func storePool(ctx context.Context, previous, snapshot string) (bool, error) {
	path := recommendationPoolPath()
	unlock, err := lockPlayerFile(ctx, path)
	if err != nil {
		return false, err
	}
	defer unlock()
	current, err := poolData(ctx)
	if err != nil || current != previous {
		return false, err
	}
	if err = ctx.Err(); err != nil {
		return false, err
	}
	err = writePlayerFile(path, json.RawMessage(snapshot))
	return err == nil, err
}
