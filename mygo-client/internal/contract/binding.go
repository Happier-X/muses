package contract

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"reflect"
	"strings"
)

type Method struct {
	Name, Stage, Command, Fields string
	Result                       reflect.Type
}

// 参数契约改变时拒绝旧宿主请求，避免错位的参数落入写操作。
func (m Method) ID() string {
	h := fnv.New64a()
	fmt.Fprintf(h, "named/%s/%s/%s", m.Stage, m.Command, m.Fields)
	return fmt.Sprintf("%s-%x", m.Name, h.Sum64())
}

type Parameter struct {
	Key, Kind string
	Required  bool
}

func (m Method) Params() []Parameter {
	reserved := map[string]bool{"op": true, "action": true, "stage": true}
	if m.Command != "" {
		reserved[m.commandKey()] = true
	}
	var result []Parameter
	for _, arg := range strings.Fields(m.Fields) {
		k, t, ok := strings.Cut(arg, ":")
		t, required := strings.CutSuffix(t, "!")
		if !ok || k == "" || reserved[k] || len(t) != 1 || !strings.Contains("bsnjx", t) {
			panic("无效的命令参数 " + m.Name + "." + arg)
		}
		reserved[k] = true
		result = append(result, Parameter{k, t, required})
	}
	return result
}

func (m Method) commandKey() string {
	if m.Stage == "downloadAttempt" {
		return "event"
	}
	return "cmd"
}

type binding struct {
	Method
	params []Parameter
}

var bindings = func() map[string]binding {
	out := map[string]binding{}
	for _, m := range Methods {
		out[m.ID()] = binding{m, m.Params()}
	}
	return out
}()

// 按字段名还原调用。任何字段遗漏、类型不符或扩展字段越权都要在执行前拒绝。
func Bind(id string, args, extra map[string]any) (string, map[string]any, bool) {
	b, ok := bindings[id]
	if !ok || args == nil {
		return "", nil, false
	}
	data := map[string]any{"action": "workflow", "stage": b.Stage, "op": "metadata"}
	if b.Command != "" {
		data[b.commandKey()] = b.Command
	}
	count := 0
	allowExtra := false
	for _, p := range b.params {
		if p.Kind == "x" {
			allowExtra = true
			continue
		}
		v, found := args[p.Key]
		if !found || !matchesParameter(b.Name, p, v) {
			return "", nil, false
		}
		count++
		data[p.Key] = v
	}
	if count != len(args) || (!allowExtra && len(extra) > 0) {
		return "", nil, false
	}
	for k, v := range extra {
		if _, exists := data[k]; exists {
			return "", nil, false
		}
		data[k] = v
	}
	return b.Stage, data, true
}

func matchesParameter(name string, p Parameter, v any) bool {
	if v == nil {
		return !p.Required
	}
	switch p.Kind {
	case "n":
		_, ok := v.(json.Number)
		return ok
	case "s":
		_, ok := v.(string)
		return ok
	case "b":
		_, ok := v.(bool)
		return ok
	case "j":
		t := Inputs[name+"."+p.Key]
		if t == nil {
			return true
		}
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		switch t.Kind() {
		case reflect.Map, reflect.Struct:
			_, ok := v.(map[string]any)
			return ok
		case reflect.Slice:
			_, ok := v.([]any)
			return ok
		case reflect.String:
			_, ok := v.(string)
			return ok
		case reflect.Bool:
			_, ok := v.(bool)
			return ok
		default:
			_, ok := v.(json.Number)
			return ok
		}
	}
	return false
}

// 按职责分组，生成器与测试共用这一份阶段归属。
func (m Method) Domain() string {
	switch m.Stage {
	case "destination", "downloadAction", "downloadAttempt", "downloadControl", "downloadMeta", "downloadWork", "duplicates", "routing", "taskFlow", "transport":
		return "Download"
	case "coverStore", "credentialPlan", "dav", "fileRevision", "pendingAudio", "storagePlan", "syncPlan":
		return "Storage"
	case "listeningFlow", "onlineSession", "playback", "queue", "queueEdit", "records", "scanPlan", "sessionPlan", "sessionStore", "settings":
		return "Library"
	case "audio", "lyricDisplay", "mediaPlan", "overlayControl", "playerCommand":
		return "Media"
	case "builtin", "lx", "lxCodec", "lxRuntime", "sourcePlan", "sourceUpdate":
		return "Source"
	case "catalogBudget", "chains", "discover", "httpPolicy", "lrcHit", "lrcUrl", "lyricPlan", "memo", "negativeCache", "providerPolicy", "requestPlan", "searchPlan":
		return "Search"
	case "wyCrypto":
		return "Search"
	case "aiInput", "available", "draft", "review", "reviewCommand", "reviewControl", "reviewField", "reviewLifecycle", "reviewSession", "reviewSnapshot":
		return "Review"
	case "batch", "batchProgress", "checkSelection", "historyPreview", "scrapeCommand", "scrapePage":
		return "Batch"
	case "journalPlan", "tagPlan", "tagTransaction", "writePlan", "writeRun":
		return "Write"
	case "hostRoute":
		return "Bridge"
	}
	panic("未分组的命令 " + m.Name)
}
