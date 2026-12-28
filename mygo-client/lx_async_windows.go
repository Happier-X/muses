package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/fastschema/qjs"
	"muses/mygo-client/internal/contract"
	workflow "muses/mygo-client/internal/metadata"
)

var lxReadClient = &http.Client{
	Transport: lxTransport,
	CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if len(via) >= 6 || !validLxURL(next.URL) || !strings.EqualFold(next.URL.Host, via[0].URL.Host) || next.URL.Scheme != via[0].URL.Scheme {
			return errors.New("脚本请求重定向无效")
		}
		return nil
	},
}

type lxInitTask struct {
	ID                 int
	Kind, URL, Options string
	MS                 int64
	plan               contract.HttpPlan
}
type lxInitReply struct {
	ID    int    `json:"id"`
	Value string `json:"value"`
	Error string `json:"error"`
}

func pumpLxInit(ctx context.Context, vm *qjs.Runtime, client *http.Client, request *lxInvocation) (*workflow.LXCapabilities, error) {
	const parallel = 8
	done := make(chan lxInitReply, parallel)
	active, total := 0, 0
	invoked := false
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		v, err := vm.Eval("tasks.js", qjs.Code("globalThis.__musesStep()"))
		if err != nil {
			return nil, ctx.Err()
		}
		raw := v.String()
		v.Free()
		var state struct {
			Payload, Result string
			Failed          bool
			Tasks           []lxInitTask
		}
		if raw == "" || len(raw) > 2*maxLxScriptBytes || json.Unmarshal([]byte(raw), &state) != nil {
			return nil, nil
		}
		total += len(state.Tasks)
		if total > 64 || active+len(state.Tasks) > parallel {
			return nil, errors.New("脚本初始化任务过多")
		}
		// 整批检查后才发请求，避免同批中的不兼容任务触发宿主回退时重复访问。
		for i := range state.Tasks {
			task := &state.Tasks[i]
			if task.Kind == "sleep" {
				continue
			}
			if client == nil || task.Kind != "http" {
				return nil, nil
			}
			var ok bool
			if request != nil {
				task.plan, ok = workflow.LXRequestPlan(task.Options)
			} else {
				task.plan, ok = workflow.LXReadPlan(task.Options)
			}
			if !ok {
				return nil, nil
			}
		}
		if state.Failed {
			return nil, errors.New("音源处理请求失败")
		}
		if invoked && state.Result != "" {
			request.value = workflow.LXResponse(request.method, state.Result)
			return nil, ctx.Err()
		}
		if !invoked && state.Payload != "" {
			if len(state.Payload) > maxLxScriptBytes || !json.Valid([]byte(state.Payload)) {
				return nil, nil
			}
			if request == nil || request.method == "" {
				return workflow.LXDeclaredCapabilities(state.Payload), ctx.Err()
			}
			code := workflow.LXInvokeScript(request.path, request.method, request.quality, state.Payload)
			if code == "" {
				return nil, nil
			}
			invoked = true
			result, err := vm.Eval("request.js", qjs.Code(code+"\n;void 0;"))
			if err != nil {
				return nil, err
			}
			result.Free()
			for _, task := range state.Tasks {
				active++
				go task.run(ctx, client, done)
			}
			continue
		}
		for _, task := range state.Tasks {
			active++
			go task.run(ctx, client, done)
		}
		if active == 0 {
			return nil, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case reply := <-done:
			active--
			data, _ := json.Marshal(reply)
			arg := vm.Context().NewString(string(data))
			v, err := vm.Context().Global().InvokeJS("__musesFinish", arg)
			arg.Free()
			if err != nil {
				return nil, ctx.Err()
			}
			v.Free()
			// InvokeJS 只完成当前调用，先让 QuickJS 执行 Promise 回调，再读取下一批任务。
			v, err = vm.Eval("microtasks.js", qjs.Code("void 0"))
			if err != nil {
				return nil, ctx.Err()
			}
			v.Free()
		}
	}
}

func (task lxInitTask) run(ctx context.Context, client *http.Client, done chan<- lxInitReply) {
	reply := lxInitReply{ID: task.ID}
	if task.Kind == "sleep" {
		delay := time.Duration(min(max(task.MS, 0), contract.ScriptMaxSleep)) * time.Millisecond
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	} else {
		value, err := readLxResponse(ctx, client, task.URL, task.plan)
		if err != nil {
			reply.Error = "脚本网络请求失败"
		} else {
			reply.Value = value
		}
	}
	select {
	case done <- reply:
	case <-ctx.Done():
	}
}

func readLxResponse(ctx context.Context, client *http.Client, address string, plan contract.HttpPlan) (string, error) {
	if plan.Timeout != nil && *plan.Timeout > 0 && *plan.Timeout < 8000 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(*plan.Timeout)*time.Millisecond)
		defer cancel()
	}
	var input io.Reader
	if plan.Body != nil {
		input = strings.NewReader(*plan.Body)
	}
	req, err := http.NewRequestWithContext(ctx, plan.Method, address, input)
	if err != nil || !validLxURL(req.URL) {
		return "", errors.New("脚本请求地址无效")
	}
	for k, v := range plan.Headers {
		req.Header.Set(k, v)
	}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxLxScriptBytes+1))
	if err != nil {
		return "", err
	}
	if len(body) > maxLxScriptBytes {
		return "", errors.New("脚本响应超过 2 MiB")
	}
	headers := map[string]string{}
	for key, values := range res.Header {
		headers[strings.ToLower(key)] = strings.Join(values, ", ")
	}
	data, err := json.Marshal(map[string]any{"body": string(body), "statusCode": res.StatusCode, "headers": headers})
	return string(data), err
}
