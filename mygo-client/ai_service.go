package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
)

const aiEditor = "/explore/recommendations-editor"
const aiSettings = "/explore/recommendations-settings"

func aiBase(value string) (string, error) {
	value = strings.Map(func(r rune) rune {
		switch r {
		case '\r', '\n', '\t', '\u200b', '\ufeff':
			return -1
		}
		return r
	}, value)
	value = strings.TrimRight(strings.TrimSpace(value), "/")
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || strings.IndexFunc(value, unicode.IsSpace) >= 0 || strings.ContainsAny(value, "?#\\") {
		return "", errors.New("服务地址无效，请使用不含参数或登录信息的 HTTP 或 HTTPS 地址")
	}
	return value, nil
}

// 已保存的密钥仅可用于原服务，不能随编辑中的地址迁移。
func aiEndpoint(ctx context.Context, address, key string) (recommendationConfig, error) {
	base, err := aiBase(address)
	if err != nil {
		return recommendationConfig{}, err
	}
	cfg := recommendationConfig{BaseURL: base, APIKey: strings.TrimSpace(key)}
	if cfg.APIKey == "" {
		stored, err := loadRecommendationConfig(ctx, aiEditor)
		if err != nil {
			return recommendationConfig{}, err
		}
		saved, err := aiBase(stored.BaseURL)
		if err != nil || saved != base {
			return recommendationConfig{}, errors.New("服务地址已变更，请输入对应的 API 密钥")
		}
		cfg.APIKey = strings.TrimSpace(stored.APIKey)
	}
	if cfg.APIKey == "" {
		return recommendationConfig{}, errors.New("请输入 API 密钥")
	}
	return cfg, nil
}

func aiRequest(ctx context.Context, cfg recommendationConfig, path string, payload any, out any) error {
	base, err := aiBase(cfg.BaseURL)
	if err != nil {
		return err
	}
	if strings.TrimSpace(cfg.APIKey) == "" {
		return errors.New("请输入 API 密钥")
	}
	method := http.MethodGet
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return errors.New("无法生成模型请求")
		}
		body = bytes.NewReader(raw)
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, body)
	if err != nil {
		return errors.New("无法创建模型请求")
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.APIKey))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("AI 服务连接失败，请检查地址或网络")
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("AI 服务返回 %d", resp.StatusCode)
	}
	const limit = 4 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || len(raw) > limit || json.Unmarshal(raw, out) != nil {
		return errors.New("AI 响应过大或格式无效")
	}
	return nil
}

func aiModels(ctx context.Context, address, key string) ([]string, error) {
	cfg, err := aiEndpoint(ctx, address, key)
	if err != nil {
		return nil, err
	}
	var reply struct{ Data []struct{ ID any } }
	if err := aiRequest(ctx, cfg, "/models", nil, &reply); err != nil {
		return nil, err
	}
	if reply.Data == nil {
		return nil, errors.New("模型列表缺少 data")
	}
	var models []string
	seen := map[string]bool{}
	for _, item := range reply.Data {
		id, _ := item.ID.(string)
		id = strings.TrimSpace(id)
		if id != "" && !seen[id] {
			models = append(models, id)
			seen[id] = true
		}
	}
	return models, nil
}

func aiComplete(ctx context.Context, cfg recommendationConfig, system, prompt string, temperature float64) (string, error) {
	payload := map[string]any{"model": strings.TrimSpace(cfg.Model), "stream": false, "temperature": temperature,
		"messages": []map[string]string{{"role": "system", "content": system}, {"role": "user", "content": prompt}}}
	var response struct {
		Choices []struct{ Message struct{ Content string } }
	}
	if err := aiRequest(ctx, cfg, "/chat/completions", payload, &response); err != nil {
		return "", err
	}
	if len(response.Choices) == 0 || strings.TrimSpace(response.Choices[0].Message.Content) == "" {
		return "", errors.New("AI 响应缺少内容")
	}
	return response.Choices[0].Message.Content, nil
}

func aiConfigured(ctx context.Context) (recommendationConfig, error) {
	cfg, err := loadRecommendationConfig(ctx, aiEditor)
	if err != nil {
		return recommendationConfig{}, err
	}
	if strings.TrimSpace(cfg.APIKey) == "" || strings.TrimSpace(cfg.BaseURL) == "" || strings.TrimSpace(cfg.Model) == "" {
		return recommendationConfig{}, errors.New("请先在设置中填写 AI 服务地址、模型和 API 密钥")
	}
	return cfg, nil
}

func saveAI(ctx context.Context, input recommendationConfig, test bool) (recommendationConfig, error) {
	cfg, err := aiEndpoint(ctx, input.BaseURL, input.APIKey)
	if err != nil {
		return recommendationConfig{}, err
	}
	cfg.Model = strings.TrimSpace(input.Model)
	if cfg.Model == "" {
		return recommendationConfig{}, errors.New("请输入模型名称")
	}
	var saved recommendationConfig
	body := map[string]string{"baseUrl": cfg.BaseURL, "model": cfg.Model, "apiKey": cfg.APIKey, "serviceName": strings.TrimSpace(input.ServiceName)}
	if err := call(ctx, aiSettings, body, &saved); err != nil {
		return recommendationConfig{}, err
	}
	if test {
		request, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		_, err := aiComplete(request, cfg, "你是连通性测试助手。", "只回复两个字：正常", 0.7)
		switch {
		case err == nil:
			saved.TestStatus = "连接成功"
		case errors.Is(err, context.DeadlineExceeded):
			saved.TestStatus = "连接测试超时，配置已保存"
		default:
			saved.TestStatus = "连接失败，配置已保存，请检查服务地址、密钥和模型"
		}
	}
	return saved, nil
}
