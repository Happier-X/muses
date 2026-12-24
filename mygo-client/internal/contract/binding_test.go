package contract

import (
	"encoding/json"
	"maps"
	"testing"
)

func TestCommandArguments(t *testing.T) {
	for _, m := range Methods {
		t.Run(m.Name, func(t *testing.T) {
			params := m.Params()
			args := map[string]any{}
			for _, p := range params {
				if p.Kind != "x" {
					args[p.Key] = map[string]any{"n": json.Number("1"), "b": true, "s": p.Key}[p.Kind]
				}
			}
			stage, data, ok := Bind(m.ID(), args, nil)
			if !ok || stage != m.Stage {
				t.Fatal(stage, ok)
			}
			if m.Command != "" && data[m.commandKey()] != m.Command {
				t.Fatal(data)
			}
			for _, p := range params {
				if p.Kind != "x" && data[p.Key] != args[p.Key] {
					t.Fatal(data, p.Key)
				}
			}
			for _, p := range params {
				if p.Kind == "x" {
					continue
				}
				invalid := maps.Clone(args)
				delete(invalid, p.Key)
				if _, _, ok := Bind(m.ID(), invalid, nil); ok {
					t.Fatal("接受了缺失字段", p.Key)
				}
				if p.Required {
					invalid[p.Key] = nil
					if _, _, ok := Bind(m.ID(), invalid, nil); ok {
						t.Fatal("必填字段为空", p.Key)
					}
				}
				if p.Kind != "j" {
					invalid[p.Key] = map[string]any{}
					if _, _, ok := Bind(m.ID(), invalid, nil); ok {
						t.Fatal("字段类型不符", p.Key)
					}
				}
			}
			bad := maps.Clone(args)
			bad["unknownField"] = true
			if _, _, ok := Bind(m.ID(), bad, nil); ok {
				t.Fatal("参数数量错误")
			}
			if _, _, ok := Bind(m.ID(), args, map[string]any{"stage": "other"}); ok {
				t.Fatal("允许覆盖路由字段")
			}
			stale := m
			stale.Fields += " changed:b"
			if _, _, ok := Bind(stale.ID(), args, nil); ok {
				t.Fatal("旧接口不应继续调用")
			}
		})
	}
}
func TestSettingsAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range Settings {
		if seen[s.Key] || s.Key == "" {
			t.Fatal(s.Key)
		}
		seen[s.Key] = true
		if s.Max > s.Min {
			n := s.Default.(int)
			if n < s.Min || n > s.Max {
				t.Fatal(s.Key, n)
			}
		}
	}
}
