package updater

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"
)

const releaseBase = "https://github.com/Happier-X/muses/releases"
const releaseAPI = "https://api.github.com/repos/Happier-X/muses/releases/latest"

// AndroidAssetName 保持安装渠道和当前进程架构，未知架构使用通用包。
func AndroidAssetName(packageName, arch string) func(string) string {
	suffix := ""
	if packageName == "com.miui.player" {
		suffix = "-mi"
	}
	switch arch {
	case "arm64":
		suffix += "-arm64-v8a"
	case "arm":
		suffix += "-armeabi-v7a"
	case "amd64":
		suffix += "-x86_64"
	}
	return func(tag string) string { return "muses-" + tag + suffix + ".apk" }
}

type release struct {
	Tag, Name, URL, Page, Notes, Digest string
	Size                                int64
}

func (r release) verified() bool {
	digest, ok := strings.CutPrefix(r.Digest, "sha256:")
	data, err := hex.DecodeString(digest)
	return ok && err == nil && len(data) == 32
}

var versionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)[.](0|[1-9][0-9]*)[.](0|[1-9][0-9]*)$`)

func versionBase(v string) (string, bool) {
	v = strings.TrimPrefix(v, "v")
	v, _, _ = strings.Cut(v, "+")
	v = strings.TrimSuffix(v, "-miui")
	base, _, pre := strings.Cut(v, "-")
	return base, pre
}

func validVersion(v string) bool { base, _ := versionBase(v); return versionPattern.MatchString(base) }

func isNewer(tag, installed string) bool {
	latest := strings.TrimPrefix(tag, "v")
	base, pre := versionBase(installed)
	if !strings.HasPrefix(tag, "v") || !versionPattern.MatchString(latest) || !versionPattern.MatchString(base) {
		return false
	}
	parts := strings.Split(base, ".")
	for i, value := range strings.Split(latest, ".") {
		if len(value) != len(parts[i]) {
			return len(value) > len(parts[i])
		}
		if value != parts[i] {
			return value > parts[i]
		}
	}
	return pre
}

func (s *Service) fetch(ctx context.Context) (release, error) {
	var err error
	for range 2 {
		if ctx.Err() != nil {
			return release{}, ctx.Err()
		}
		request, cancel := context.WithTimeout(ctx, 12*time.Second)
		var result release
		result, err = s.fetchOnce(request)
		cancel()
		if err == nil {
			return result, nil
		}
	}
	fallback, fallbackErr := s.fetchFallback(ctx)
	if fallbackErr == nil {
		return fallback, nil
	}
	return release{}, fallbackErr
}

func (s *Service) fetchFallback(ctx context.Context) (release, error) {
	request, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(request, http.MethodGet, releaseBase+"/latest", nil)
	if err != nil {
		return release{}, err
	}
	req.Header.Set("User-Agent", "Muses/"+s.config.Version)
	client := *s.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 300 || resp.StatusCode >= 400 {
		return release{}, fmt.Errorf("检查更新失败（HTTP %d）", resp.StatusCode)
	}
	location, err := resp.Location()
	if err != nil {
		return release{}, err
	}
	tag := path.Base(location.Path)
	if !strings.HasPrefix(tag, "v") || !versionPattern.MatchString(strings.TrimPrefix(tag, "v")) {
		return release{}, errors.New("发布页缺少有效版本号")
	}
	if !isNewer(tag, s.config.Version) {
		return release{}, nil
	}
	name := s.config.AssetName(tag)
	digest, err := s.fetchChecksum(request, tag, name)
	if err != nil {
		return release{}, err
	}
	return release{
		Tag: tag, Name: name, URL: releaseBase + "/download/" + tag + "/" + name,
		Page: releaseBase + "/tag/" + tag, Digest: digest,
	}, nil
}

func (s *Service) fetchChecksum(ctx context.Context, tag, name string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseBase+"/download/"+tag+"/SHA256SUMS", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Muses/"+s.config.Version)
	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errors.New("正式发布缺少安装包校验信息")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 || strings.TrimPrefix(fields[1], "*") != name {
			continue
		}
		digest := "sha256:" + strings.ToLower(fields[0])
		if !(release{Digest: digest}).verified() {
			continue
		}
		return digest, nil
	}
	return "", errors.New("正式发布缺少安装包校验信息")
}

func (s *Service) fetchOnce(ctx context.Context) (release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseAPI, nil)
	if err != nil {
		return release{}, err
	}
	req.Header.Set("User-Agent", "Muses/"+s.config.Version)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := s.client.Do(req)
	if err != nil {
		return release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return release{}, fmt.Errorf("检查更新失败（HTTP %d）", resp.StatusCode)
	}
	var data struct {
		Tag               string `json:"tag_name"`
		Body              string
		Draft, Prerelease bool
		Assets            []struct {
			Name, Digest string
			Size         int64
			URL          string `json:"browser_download_url"`
		}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&data); err != nil {
		return release{}, err
	}
	if data.Draft || data.Prerelease || !isNewer(data.Tag, s.config.Version) {
		return release{}, nil
	}
	name := s.config.AssetName(data.Tag)
	for _, asset := range data.Assets {
		if asset.Name == name && asset.URL == releaseBase+"/download/"+data.Tag+"/"+name {
			return release{Tag: data.Tag, Name: name, URL: asset.URL, Page: releaseBase + "/tag/" + data.Tag, Notes: data.Body, Digest: asset.Digest, Size: asset.Size}, nil
		}
	}
	return release{}, errors.New("正式发布没有适用于此平台的安装包")
}
