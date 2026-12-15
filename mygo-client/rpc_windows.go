package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type endpoint struct {
	Port  int
	Token *string
}

func handshake(data []byte) (endpoint, error) {
	var e endpoint
	if json.Unmarshal(data, &e) != nil || e.Port < 1 || e.Port > 65535 || e.Token == nil ||
		(*e.Token == "" && e.Port != 47821) || strings.ContainsAny(*e.Token, "\r\n") {
		return endpoint{}, errors.New("引擎握手无效，请检查 engine.json")
	}
	return e, nil
}

var local = &http.Client{
	Transport:     &http.Transport{},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func call(ctx context.Context, path string, body any, out any) error {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		var err error
		base, err = os.UserHomeDir()
		if err != nil {
			return err
		}
	}
	data, err := os.ReadFile(filepath.Join(base, "Muses", "engine.json"))
	if err != nil {
		return errors.New("无法读取握手文件，请先启动 Muses 引擎")
	}
	e, err := handshake(data)
	if err != nil {
		return err
	}
	return e.request(ctx, local, path, body, out)
}

func (e endpoint) request(ctx context.Context, c *http.Client, path string, body, out any) error {
	method := http.MethodGet
	var buf bytes.Buffer
	if body != nil {
		method = http.MethodPost
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d%s", e.Port, path), &buf)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if *e.Token != "" {
		req.Header.Set("Authorization", "Bearer "+*e.Token)
	}
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	dec := json.NewDecoder(res.Body)
	if res.StatusCode != 200 {
		var detail struct{ Error string }
		_ = dec.Decode(&detail)
		return fmt.Errorf("引擎 HTTP %d %s", res.StatusCode, detail.Error)
	}
	return dec.Decode(out)
}
