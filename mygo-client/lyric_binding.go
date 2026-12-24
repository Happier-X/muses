package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// 保留旧版单文件格式，键中的冒号不能直接用作 Windows 文件名。
type lyricBinding struct {
	Source     string `json:"source"`
	Provider   string `json:"provider"`
	Resource   string `json:"resourceValue"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	DurationMS int64  `json:"durationMs"`
}

func (b lyricBinding) stableKey() string { return b.Source + ":" + b.Provider + ":" + b.Resource }

type lyricBindings struct {
	dir string
	mu  sync.Mutex
}

func (s *lyricBindings) path() string { return filepath.Join(s.dir, "muses_lyric_bindings.json") }
func (s *lyricBindings) entries() (map[string]json.RawMessage, error) {
	raw, err := os.ReadFile(s.path())
	entries := make(map[string]json.RawMessage)
	if errors.Is(err, os.ErrNotExist) {
		return entries, nil
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(raw, &entries) != nil || entries == nil {
		return nil, errors.New("歌词绑定文件已损坏")
	}
	return entries, nil
}
func (s *lyricBindings) read(key string) (lyricBinding, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.entries()
	if err != nil {
		return lyricBinding{}, false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(entries[key], &fields) != nil {
		return lyricBinding{}, false
	}
	value := func(k string) string {
		raw := fields[k]
		if len(raw) == 0 || raw[0] == '{' || raw[0] == '[' || string(raw) == "null" {
			return ""
		}
		if raw[0] != '"' {
			return string(raw)
		}
		var v string
		_ = json.Unmarshal(raw, &v)
		return v
	}
	src := value("source")
	if (src != "AmlL" && src != "Provider") || fields["resourceValue"] == nil {
		return lyricBinding{}, false
	}
	duration, err := strconv.ParseInt(value("durationMs"), 10, 64)
	if err != nil {
		duration = 0
	}
	provider := value("provider")
	if strings.TrimSpace(provider) == "" {
		provider = ""
	}
	return lyricBinding{src, provider, value("resourceValue"), value("title"), value("artist"), duration}, true
}
func compactBindingJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(buf.Bytes()), nil
}
func (s *lyricBindings) write(key string, b lyricBinding) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.entries()
	if err != nil {
		return err
	}
	entries[key], err = compactBindingJSON(b)
	if err != nil {
		return err
	}
	return s.persist(entries)
}
func (s *lyricBindings) clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.persist(map[string]json.RawMessage{})
}
func (s *lyricBindings) persist(entries map[string]json.RawMessage) error {
	data, err := compactBindingJSON(entries)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(s.dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, ".bindings-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), s.path())
}
