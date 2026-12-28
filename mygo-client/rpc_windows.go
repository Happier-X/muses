package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"muses/mygo-client/internal/contract"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

type endpoint contract.EngineEndpoint

func handshake(data []byte) (endpoint, error) {
	var e endpoint
	if json.Unmarshal(data, &e) != nil || e.Port < 1 || e.Port > 65535 || e.Token == nil ||
		(*e.Token == "" && e.Port != contract.EngineDevPort) || strings.ContainsAny(*e.Token, "\r\n") {
		return endpoint{}, errors.New("引擎握手无效，请检查 engine.json")
	}
	return e, nil
}

var local = &http.Client{
	Transport:     &http.Transport{},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func mediaPath(path, id string) string {
	return path + "?songId=" + url.QueryEscape(id)
}

func media(ctx context.Context, path, id string, out any) error {
	return call(ctx, mediaPath(path, id), nil, out)
}

func call(ctx context.Context, path string, body any, out any) error {
	e, err := readEndpoint()
	if errors.Is(err, errEngineNotStarted) && desktopRoute(path) {
		return desktopCall(ctx, path, body, out)
	}
	if err != nil {
		if err = ensureEngineFn(ctx); err != nil {
			return err
		}
		if e, err = readEndpoint(); err != nil {
			return err
		}
	}
	send := func(e endpoint) error {
		if err := restoredTracks.register(ctx, e); err != nil {
			return err
		}
		return e.request(ctx, local, path, body, out)
	}
	err = send(e)
	// Windows 的 ConnectEx 返回 Winsock 错误码，和 Go 的通用 ECONNREFUSED 不同。
	if !errors.Is(err, windows.WSAECONNREFUSED) {
		return err
	}
	if desktopRoute(path) {
		return desktopCall(ctx, path, body, out)
	}
	if ensureErr := ensureEngineFn(ctx); ensureErr != nil {
		return ensureErr
	}
	fresh, readErr := readEndpoint()
	if readErr != nil {
		return readErr
	}
	if err = send(fresh); errors.Is(err, windows.WSAECONNREFUSED) {
		return errors.New("无法连接本机 Muses 引擎，请重试")
	}
	return err
}

var errEngineNotStarted = errors.New("未找到 Muses 引擎握手文件")

func readEndpoint() (endpoint, error) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		var err error
		base, err = os.UserHomeDir()
		if err != nil {
			return endpoint{}, err
		}
	}
	data, err := os.ReadFile(filepath.Join(base, "Muses", contract.EngineFile))
	if errors.Is(err, os.ErrNotExist) {
		return endpoint{}, errEngineNotStarted
	}
	if err != nil {
		return endpoint{}, errors.New("无法读取 Muses 引擎握手文件")
	}
	return handshake(data)
}

type engineHTTPError struct {
	status int
	detail string
}

func (e *engineHTTPError) Error() string {
	return fmt.Sprintf("引擎 HTTP %d %s", e.status, e.detail)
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
		if callback := catalogCallback(); callback != "" {
			req.Header.Set(contract.CatalogHeader, callback)
		}
	}
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if dst, ok := out.(*[]byte); ok {
		if res.StatusCode == http.StatusNotFound {
			*dst = nil
			return nil
		}
		if res.StatusCode == http.StatusOK {
			const limit = 16 << 20
			data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
			if len(data) > limit {
				return errors.New("封面超过 16 MiB")
			}
			*dst = data
			return err
		}
	}
	dec := json.NewDecoder(res.Body)
	if res.StatusCode != 200 {
		var detail struct{ Error string }
		_ = dec.Decode(&detail)
		return &engineHTTPError{status: res.StatusCode, detail: detail.Error}
	}
	return dec.Decode(out)
}
