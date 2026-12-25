package main

import (
	"muses/mygo-client/internal/contract"
	"strings"
	"testing"
)

func TestGeneratedContracts(t *testing.T) {
	fields := map[string]bool{}
	for _, method := range contract.Methods {
		for _, p := range method.Params() {
			if p.Kind == "j" {
				fields[method.Name+"."+p.Key] = true
			}
		}
	}
	for key := range contract.Inputs {
		if !fields[key] {
			t.Error("不存在的宿主参数", key)
		}
	}
	api := string(render(contract.Methods))
	for _, m := range contract.NativeMethods {
		if strings.Count(api, "fun "+m.Name+"(") != 1 {
			t.Error(m.Name)
		}
	}
	for _, route := range contract.Routes {
		if !strings.Contains(api, "\""+strings.Fields(route)[0]+"\" -> ") {
			t.Error(route)
		}
	}
	_, enabled, found := strings.Cut(api, "class Enabled(")
	body, _, _ := strings.Cut(enabled, "\n    }")
	if !found || !strings.Contains(body, "val id get()") || !strings.Contains(body, "val enabled get()") {
		t.Error("切换脚本开关必须提供编号和开关状态")
	}
	models := renderModels()
	for _, union := range contract.Unions {
		if !strings.Contains(models[union.Package].String(), "sealed interface "+union.Name) {
			t.Error(union.Name)
		}
	}
}

func TestAdaptersMatchOperations(t *testing.T) {
	for _, scope := range []string{"review", "shell", "services", "scripts", "sources", "engine"} {
		files := adapterFiles(scope)
		if len(files) == 0 {
			t.Fatal(scope)
		}
		for name, body := range files {
			if !strings.HasPrefix(body, "package ") || strings.Contains(body, "%!") {
				t.Fatal(scope, name)
			}
		}
	}
	for _, m := range contract.Methods {
		if m.Stage == "taskFlow" && m.Result.Name() == "DownloadTask" && !strings.Contains(transitions(), "fun "+m.Name+"(") {
			t.Fatal(m.Name)
		}
	}
	for _, c := range contract.NotificationCommands {
		if !strings.Contains(mediaCallback(), c.Action) || !strings.Contains(renderMedia(), c.Action) {
			t.Fatal(c.Key)
		}
	}
}

func TestGeneratedHostControllers(t *testing.T) {
	for _, scope := range []string{"core", "review", "scripts", "shell", "services", "sources", "engine"} {
		sources := hostSources[scope]
		if len(sources) == 0 {
			t.Fatal(scope)
		}
		for name, source := range sources {
			if strings.HasSuffix(name, ".kt") || !strings.HasPrefix(source, "package ") {
				t.Fatal(scope, name)
			}
		}
	}
}
