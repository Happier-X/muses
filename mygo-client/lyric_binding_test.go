package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLyricBindingsCompatibility(t *testing.T) {
	s := lyricBindings{dir: filepath.Join(t.TempDir(), "bindings")}
	b := lyricBinding{"AmlL", "", "res-1", "晴天", "周杰伦", 262066}
	key := b.stableKey()
	if key != "AmlL::res-1" {
		t.Fatal(key)
	}
	if _, ok := s.read(key); ok {
		t.Fatal("文件不存在")
	}
	if err := s.write(key, b); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(s.dir, "muses_lyric_bindings.json")
	data, err := os.ReadFile(file)
	if err != nil || string(data) != `{"AmlL::res-1":{"source":"AmlL","provider":"","resourceValue":"res-1","title":"晴天","artist":"周杰伦","durationMs":262066}}` {
		t.Fatal(string(data), err)
	}
	other := lyricBinding{"Provider", "kw", `res/"with\quote`, `Ti"tle\x`, "A&B", 1}
	if err := s.write(other.stableKey(), other); err != nil {
		t.Fatal(err)
	}
	b.Title = "修改"
	if err := s.write(key, b); err != nil {
		t.Fatal(err)
	}
	for _, want := range []lyricBinding{b, other} {
		if got, ok := s.read(want.stableKey()); !ok || got != want {
			t.Fatal(got)
		}
	}
	if err := s.clear(); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(file); err != nil || string(raw) != "{}" {
		t.Fatal(string(raw), err)
	}
	for _, raw := range []string{"bad", `{"k":"text"}`, `{"k":{"source":"Other","resourceValue":"x"}}`, `{"k":{"source":"Provider"}}`} {
		if err := os.WriteFile(file, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, ok := s.read("k"); ok {
			t.Fatal(raw)
		}
	}
	if err := os.WriteFile(file, []byte(`{"k":{"source":"AmlL","resourceValue":"x"},"p":{"source":"Provider","provider":"kw","resourceValue":"abc","durationMs":"123","artist":null}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got, ok := s.read("k"); !ok || got != (lyricBinding{Source: "AmlL", Resource: "x"}) {
		t.Fatal(got)
	}
	if got, ok := s.read("p"); !ok || got != (lyricBinding{"Provider", "kw", "abc", "", "", 123}) {
		t.Fatal(got)
	}
}
