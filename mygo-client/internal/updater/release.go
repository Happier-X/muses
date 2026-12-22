package updater

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const releaseBase = "https://github.com/Happier-X/muses/releases"
const releaseAPI = "https://api.github.com/repos/Happier-X/muses/releases/latest"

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
	return release{}, err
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
