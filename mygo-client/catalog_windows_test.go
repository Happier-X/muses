package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCatalogCallback(t *testing.T) {
	calls := 0
	handler := catalogHandler("secret", func(ctx context.Context, r providerRequest) (providerPage, error) {
		calls++
		return providerPage{Songs: []catalogSong{{Platform: r.Platform, Name: "乙", Artist: "甲", SongID: "42"}}}, nil
	})
	for _, tc := range []struct {
		method, path, token string
		status              int
	}{
		{"GET", "/catalog", "secret", 404},
		{"POST", "/catalog", "bad", 404},
		{"POST", "/other", "secret", 404},
		{"POST", "/catalog", "secret", 200},
	} {
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{"op":"candidates","platform":"kw","platforms":["wy"],"musicInfoJson":"{\"artist\":\"甲\",\"name\":\"乙\"}"}`))
		r.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.status || tc.status == 200 && !strings.Contains(w.Body.String(), `"songId":"42"`) {
			t.Error(w.Code, w.Body)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}
