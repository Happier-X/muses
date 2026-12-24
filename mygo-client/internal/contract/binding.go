package contract

import (
	"fmt"
	"hash/fnv"
	"reflect"
	"strings"
)

type Method struct {
	Name, Stage, Command, Fields string
	Result                       reflect.Type
}

// 参数序列改变时拒绝旧宿主请求，避免错位的参数落入写操作。
func (m Method) ID() string {
	h := fnv.New64a()
	fmt.Fprintf(h, "%s/%s/%s", m.Stage, m.Command, m.Fields)
	return fmt.Sprintf("%s-%x", m.Name, h.Sum64())
}

type Parameter struct{ Key, Kind string }

func (m Method) Params() []Parameter {
	reserved := map[string]bool{"op": true, "action": true, "stage": true}
	if m.Command != "" {
		reserved[m.commandKey()] = true
	}
	var result []Parameter
	for _, arg := range strings.Fields(m.Fields) {
		k, t, ok := strings.Cut(arg, ":")
		if !ok || k == "" || reserved[k] || len(t) != 1 || !strings.Contains("bsnjx", t) {
			panic("无效的命令参数 " + m.Name + "." + arg)
		}
		reserved[k] = true
		result = append(result, Parameter{k, t})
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

func Bind(id string, args []any, extra map[string]any) (string, map[string]any, bool) {
	b, ok := bindings[id]
	if !ok {
		return "", nil, false
	}
	data := map[string]any{"action": "workflow", "stage": b.Stage, "op": "metadata"}
	if b.Command != "" {
		data[b.commandKey()] = b.Command
	}
	allowExtra := false
	i := 0
	for _, p := range b.params {
		if p.Kind == "x" {
			allowExtra = true
			continue
		}
		if i >= len(args) {
			return "", nil, false
		}
		data[p.Key] = args[i]
		i++
	}
	if i != len(args) || (!allowExtra && len(extra) > 0) {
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
