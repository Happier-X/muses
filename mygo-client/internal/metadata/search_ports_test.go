package metadata

import (
	"muses/mygo-client/internal/contract"
	"reflect"
	"slices"
	"testing"
)

func TestSearchDiagnosticPlans(t *testing.T) {
	var binding string
	for _, method := range contract.Methods {
		if method.Name == "searchDiagnostics" {
			binding = method.ID()
		}
	}
	if binding == "" {
		t.Fatal("缺少批量诊断绑定")
	}
	ports := object{
		"TEXT": []string{"kw", "wy", "kw"}, "COVER": []string{"kw", "lrcapi"},
		"LYRICS": []string{"tx", "amll", "qrc", "wy", "amll", "tx"},
	}
	for _, options := range []object{
		{"platform": "KW", "lyricsPlatform": "TX", "maxCandidates": 1, "dimensions": []string{"LYRICS", "COVER", "TEXT"}},
		{"platform": "LRCAPI", "lyricsPlatform": "WY", "dimensions": []string{"TEXT", "COVER", "LYRICS"}},
		{"platform": "ALL", "lyricsPlatform": "ALL", "dimensions": []string{}},
	} {
		got := step(t, "binding", object{"binding": binding, "arguments": object{"options": options, "ports": ports}})
		normal := step(t, "searchPlan", object{"cmd": "ports", "options": options, "ports": ports})
		want := []any{}
		for _, target := range list(normal, "targets") {
			plan := obj(step(t, "searchPlan", object{"cmd": "ports", "options": options, "ports": ports, "target": target}))
			plan["targets"] = []any{target}
			want = append(want, plan)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("批量诊断与逐来源调度不同：%v，原结果 %v", got, want)
		}
	}
}

func TestSearchPortsDirectExecution(t *testing.T) {
	ports := object{
		"TEXT":   []string{"kw", "wy", "kw"},
		"COVER":  []string{"wy", "kw"},
		"LYRICS": []string{"tx", "wy", "amll", "qrc", "amll"},
	}
	options := object{
		"platform": "KW", "lyricsPlatform": "TX", "maxCandidates": 2,
		"dimensions": []string{"TEXT", "COVER", "LYRICS"},
	}
	run := func(target, retry object) contract.SearchPorts {
		t.Helper()
		return as[contract.SearchPorts](step(t, "searchPlan", object{
			"cmd": "ports", "options": options, "ports": ports, "target": target, "retry": retry,
		}))
	}
	check := func(got contract.SearchPorts, limit int32, text, cover, lyrics []int32) {
		t.Helper()
		if got.Limit != limit || !slices.Equal(got.Text, text) || !slices.Equal(got.Cover, cover) || !slices.Equal(got.Lyrics, lyrics) {
			t.Fatalf("来源执行顺序或候选上限不符：%+v", got)
		}
	}

	normal := run(nil, nil)
	check(normal, 2, []int32{0, 2}, []int32{1}, []int32{2, 0, 3})
	if len(normal.Targets) != 5 {
		t.Fatalf("普通搜索应按维度和来源去重诊断目标：%v", normal.Targets)
	}
	// 定向诊断保留同来源的端口，只执行指定维度，不继承普通搜索的候选上限。
	check(run(object{"dimension": "TEXT", "source": "kw"}, nil), 50, []int32{0, 2}, nil, nil)
	check(run(object{"dimension": "LYRICS", "source": "amll"}, nil), 50, nil, nil, []int32{2})
	check(run(object{"dimension": "COVER", "source": "kw"}, nil), 50, nil, []int32{1}, nil)

	// 重试仅访问失败来源。AMLL 失败才提前，重复端口只执行首个。
	check(run(nil, object{"TEXT": []string{"wy"}, "LYRICS": []string{"qrc", "amll", "wy"}}),
		50, []int32{1}, nil, []int32{2, 1, 3})
	check(run(nil, object{"LYRICS": []string{"tx"}}), 50, nil, nil, []int32{0})
	check(run(nil, object{}), 50, nil, nil, nil)
}
