package updater

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

const probeTimeout = 3 * time.Second
const transferTimeout = 15 * time.Minute

var defaultMirrors = []string{"https://gh-proxy.org/", "https://v4.gh-proxy.org/", "https://cdn.gh-proxy.org/"}

func updateClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.ResponseHeaderTimeout = 20 * time.Second
	transport.DisableCompression = true
	return &http.Client{Transport: transport, CheckRedirect: func(request *http.Request, via []*http.Request) error {
		if len(via) >= 8 || request.URL.Scheme != "https" || request.URL.User != nil {
			return errors.New("下载重定向地址无效")
		}
		return nil
	}}
}

func mirrorURLs(official string) []string {
	prefixes := defaultMirrors
	if override, ok := os.LookupEnv("MUSES_UPDATE_MIRRORS"); ok {
		prefixes = strings.Split(override, ",")
	}
	urls := make([]string, 0, len(prefixes)+1)
	seen := map[string]bool{}
	for _, prefix := range prefixes {
		parsed, err := url.Parse(strings.TrimSpace(prefix))
		if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			continue
		}
		address := strings.TrimRight(parsed.String(), "/") + "/" + official
		if !seen[address] {
			urls = append(urls, address)
			seen[address] = true
		}
		if len(urls) == 8 {
			break
		}
	}
	return append(urls, official)
}

func (s *Service) rankedSources(ctx context.Context, official string) []string {
	type result struct {
		url     string
		latency time.Duration
		ok      bool
	}
	sources := mirrorURLs(official)
	results := make(chan result, len(sources))
	for _, source := range sources {
		go func() {
			started := time.Now()
			probe, cancel := context.WithTimeout(ctx, probeTimeout)
			defer cancel()
			ok := s.probe(probe, source)
			elapsed := time.Since(started)
			parsed, _ := url.Parse(source)
			s.logger.Printf("更新源探活 %s：可用=%t，耗时=%v", parsed.Host, ok, elapsed)
			results <- result{source, elapsed, ok}
		}()
	}
	var live []result
	for range sources {
		if candidate := <-results; candidate.ok {
			live = append(live, candidate)
		}
	}
	sort.Slice(live, func(i, j int) bool { return live[i].latency < live[j].latency })
	ranked := make([]string, 0, len(live)+1)
	for _, candidate := range live {
		ranked = append(ranked, candidate.url)
	}
	return append(ranked, official)
}

func (s *Service) probe(ctx context.Context, source string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return false
	}
	req.Header.Set("Range", "bytes=0-1023")
	resp, err := s.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if (resp.StatusCode != 206 && resp.StatusCode != 200) || strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/") {
		return false
	}
	var sample [1]byte
	_, err = io.ReadFull(resp.Body, sample[:])
	return err == nil
}
