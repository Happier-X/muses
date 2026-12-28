package main

import "context"

func loadRecommendationConfig(ctx context.Context, path string) (recommendationConfig, error) {
	var data recommendationConfig
	err := call(ctx, path, nil, &data)
	return data, err
}

func storeRecommendationConfig(ctx context.Context, cfg recommendationConfig) (recommendationConfig, error) {
	var saved recommendationConfig
	body := map[string]string{"baseUrl": cfg.BaseURL, "model": cfg.Model, "apiKey": cfg.APIKey, "serviceName": cfg.ServiceName}
	err := call(ctx, aiSettings, body, &saved)
	return saved, err
}

func poolData(ctx context.Context) (string, error) { return legacyPoolData(ctx) }

func storePool(ctx context.Context, previous, snapshot string) (bool, error) {
	var result struct{ Saved bool }
	err := call(ctx, "/explore/recommendations-store", map[string]string{"previous": previous, "snapshot": snapshot}, &result)
	return result.Saved, err
}
