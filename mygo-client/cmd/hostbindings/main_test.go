package main

import (
	"muses/mygo-client/internal/contract"
	"reflect"
	"strings"
	"testing"
)

func TestBindings(t *testing.T) {
	text := string(render(contract.Methods))
	for _, m := range contract.Methods {
		if strings.Count(text, "fun "+m.Name+"(") != 1 {
			t.Fatal(m.Name)
		}
	}
	files := renderModels()
	for _, m := range contract.Models {
		name := reflect.TypeOf(m.Value).Name()
		if !strings.Contains(files[m.Package].String(), "class "+name) {
			t.Fatal(name)
		}
	}
	for _, s := range contract.Settings {
		if s.Property != "" && !strings.Contains(string(renderSettings()), "val "+s.Property+" =") {
			t.Fatal(s.Key)
		}
	}
	for i, q := range contract.Qualities {
		if contract.QualityKeys()[i] != q.Key || contract.QualityLabel(q.Key) != q.Label || !strings.Contains(string(renderQualities()), q.Name+"(") {
			t.Fatal(q.Key)
		}
	}
}
func TestRejectReservedFields(t *testing.T) {
	for _, key := range []string{"op", "action", "stage", "cmd"} {
		t.Run(key, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("命令字段冲突")
				}
			}()
			render([]contract.Method{{Name: "test", Stage: "stage", Command: "cmd", Fields: key + ":s"}})
		})
	}
}
