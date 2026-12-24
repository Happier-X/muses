package contract

import (
	"slices"
	"testing"
)

func TestCommandArguments(t *testing.T) {
	for _, m := range Methods {
		t.Run(m.Name, func(t *testing.T) {
			params := m.Params()
			args := []any{}
			for i, p := range params {
				if p.Kind != "x" {
					args = append(args, i)
				}
			}
			stage, data, ok := Bind(m.ID(), args, nil)
			if !ok || stage != m.Stage {
				t.Fatal(stage, ok)
			}
			if m.Command != "" && data[m.commandKey()] != m.Command {
				t.Fatal(data)
			}
			for i, p := range params {
				if p.Kind != "x" && data[p.Key] != i {
					t.Fatal(data, p.Key)
				}
			}
			if _, _, ok := Bind(m.ID(), append(slices.Clone(args), 1), nil); ok {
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
