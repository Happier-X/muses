package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"muses/mygo-client/internal/contract"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

const maxLxScriptBytes = contract.ScriptByteLimit

func readLxScript(input io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(input, maxLxScriptBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxLxScriptBytes {
		return "", errors.New("脚本超过 2 MiB")
	}
	if !utf8.Valid(data) {
		return "", errors.New("请选择 UTF-8 编码的脚本")
	}
	source := strings.TrimPrefix(string(data), "\uFEFF")
	if strings.TrimSpace(source) == "" {
		return "", errors.New("脚本内容为空")
	}
	return source, nil
}

func validLxURL(u *url.URL) bool {
	return u != nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil
}

var lxTransport = func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 8 * time.Second
	return t
}()

func downloadLxScript(ctx context.Context, address string) (string, error) {
	u, err := url.Parse(address)
	if err != nil || !validLxURL(u) {
		return "", errors.New("请输入有效的 HTTP 或 HTTPS 脚本网址")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	client := http.Client{Transport: lxTransport, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if len(via) >= 6 {
			return errors.New("脚本网址重定向次数过多")
		}
		if !validLxURL(next.URL) {
			return errors.New("脚本网址重定向无效")
		}
		return nil
	}}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", errors.New("脚本网址无效")
	}
	response, err := client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		// 避免错误信息中出现带访问令牌的完整网址。
		var failure *url.Error
		if errors.As(err, &failure) {
			err = failure.Err
		}
		return "", fmt.Errorf("下载脚本失败：%w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("下载脚本失败（HTTP %d）", response.StatusCode)
	}
	return readLxScript(response.Body)
}

// 编辑时保留用户提供的原网址，重定向后的临时地址不能用于后续更新。
func validateLxScript(ctx context.Context, source, address, id string) (lxValidation, error) {
	var result lxValidation
	var err error
	address = strings.TrimSpace(address)
	if address != "" {
		source, err = downloadLxScript(ctx, address)
	} else {
		source, err = readLxScript(strings.NewReader(source))
	}
	if err != nil {
		return result, err
	}
	body := map[string]string{"script": source}
	if address != "" {
		body["url"] = address
	}
	if id != "" {
		body["id"] = id
	}
	handled, err := nativeLxStage(ctx, body, &result)
	if !handled && err == nil {
		err = call(ctx, "/sources/lx-stage", body, &result)
	}
	if err == nil && result.Token == "" {
		err = errors.New("脚本校验未返回确认凭据")
	}
	return result, err
}

type lxChangeResult struct {
	Message string
	SongIDs []string
}

func importLxURL(ctx context.Context, address, id, name string) (string, error) {
	request, stop := context.WithTimeout(ctx, 70*time.Second)
	validated, err := validateLxScript(request, "", address, id)
	stop()
	if err != nil {
		return "", err
	}
	if name == "" {
		name = validated.Name
	}
	request, stop = context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	var result lxChangeResult
	err = changeLxScript(request, "/sources/lx-import", map[string]any{"token": validated.Token, "name": name}, &result)
	return result.Message, err
}
