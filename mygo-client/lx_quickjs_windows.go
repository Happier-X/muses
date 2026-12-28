package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"time"

	"github.com/fastschema/qjs"
	workflow "muses/mygo-client/internal/metadata"
)

// JavaScript 只提交任务，由同一个协程负责回送结果。后台任务不持有虚拟机。
const lxProbeBridge = `
(() => {
  let payload = "", result = "", failed = false, unsupported = false, seq = 0;
  const pending = new Map(), tasks = [];
  const schedule = task => new Promise((resolve, reject) => {
    const id = ++seq;
    pending.set(id, {resolve, reject});
    tasks.push({id, ...task});
  });
  const native = Object.assign(globalThis.__native, {
    log() {},
    resolve(slot, value) { if(slot==="desktop") result=value || "null"; },
    reject(slot) { if(slot==="desktop") failed=true; },
    sleep(ms) { return schedule({kind:"sleep", ms:Math.trunc(ms)}); },
    http(url, options) { return schedule({kind:"http", url, options}); },
    send(event, data) { if (event === "inited") payload = data; }
  });
  globalThis.__native = new Proxy(native, {
    get(target, name) {
      if (Object.hasOwn(target, name)) return target[name];
      unsupported = true;
      throw new Error("需要宿主能力");
    }
  });
  Object.defineProperty(globalThis, "__musesStep", {
    value: () => unsupported ? "" : JSON.stringify({payload, result, failed, tasks:tasks.splice(0)})
  });
  Object.defineProperty(globalThis, "__musesFinish", {
    value: raw => {
      const {id, error, value} = JSON.parse(raw);
      const task = pending.get(id);
      pending.delete(id);
      if (error) task.reject(new Error(error));
      else task.resolve(value);
    }
  });
})();`

// 参数类型沿用原宿主的转换规则，不将空值和对象隐式转成字符串。
func bindLxTools(c *qjs.Context) {
	native := c.NewObject()
	for _, method := range workflow.LXToolNames() {
		native.SetPropertyStr(method, c.Function(func(call *qjs.This) (*qjs.Value, error) {
			args := call.Args()
			if (method == "inflate" || method == "deflate") && (len(args) == 0 || !args[0].IsString()) {
				return c.NewNull(), nil
			}
			var text [4]string
			for i, arg := range args[:min(len(args), len(text))] {
				if arg.IsString() {
					text[i] = arg.String()
				}
			}
			size := 0
			if method == "randomBytes" && len(args) > 0 && args[0].IsNumber() {
				// 先限定到宿主整数范围，防止大数转换后绕过随机字节长度检查。
				size = int(min(max(args[0].Float64(), 0), math.MaxInt32))
			}
			value, ok := workflow.LXTool(method, text, size)
			if !ok {
				return nil, errors.New("脚本工具调用失败：" + method)
			}
			return c.NewString(value), nil
		}))
	}
	c.Global().SetPropertyStr("__native", native)
}

func inspectLxScript(ctx context.Context, source string) (*workflow.LXCapabilities, error) {
	return runLxInit(ctx, source, nil)
}

func inspectInstalledLxScript(ctx context.Context, source string) (*workflow.LXCapabilities, error) {
	return runLxInit(ctx, source, lxReadClient)
}

// 只共享编译后的 WebAssembly 模块，脚本全局变量和堆不跨预检复用。
func runLxInit(ctx context.Context, source string, client *http.Client) (*workflow.LXCapabilities, error) {
	return runLxVM(ctx, source, client, nil)
}

func runLxVM(ctx context.Context, source string, client *http.Client, request *lxInvocation) (info *workflow.LXCapabilities, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(source) > maxLxScriptBytes {
		return nil, errors.New("脚本超过 2 MiB")
	}
	timeout := 8 * time.Second
	if request != nil {
		timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// 虚拟机在中断后的资源释放阶段也可能抛出异常，不能让外部脚本终止客户端。
	defer func() {
		if recover() != nil {
			info, err = nil, ctx.Err()
			if err == nil {
				err = errors.New("音源脚本预检异常")
			}
		}
	}()
	vm, err := qjs.New(qjs.Option{Context: ctx, CloseOnContextDone: true, DisableFilesystem: true, MemoryLimit: 32 << 20, Stdout: io.Discard, Stderr: io.Discard})
	if err != nil {
		return nil, ctx.Err()
	}
	defer vm.Close()
	bindLxTools(vm.Context())
	for _, part := range []struct{ file, code string }{
		{"environment.js", lxProbeBridge + workflow.LXBootstrap(source)},
		{"source.js", source + "\n;void 0;"},
	} {
		v, err := vm.Eval(part.file, qjs.Code(part.code))
		if err != nil {
			return nil, ctx.Err()
		}
		v.Free()
	}
	return pumpLxInit(ctx, vm, client, request)
}

func nativeLxStage(ctx context.Context, body map[string]string, result *lxValidation) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	// 与宿主一致，即使本次脚本超时也不能继续确认上次的草稿。
	catalogDispatch(ctx, []byte(`{"op":"sourceManager","cmd":"reset"}`), nil)
	source := body["script"]
	info, err := inspectLxScript(ctx, source)
	if err != nil || info == nil {
		return false, err
	}
	return saveLxDraft(ctx, body, result, info)
}

func saveLxDraft(ctx context.Context, body map[string]string, result *lxValidation, info *workflow.LXCapabilities) (bool, error) {
	source := body["script"]
	// 与宿主共用草稿、有效期、替换校验和保存入口，预检不直接写入脚本文件。
	req := map[string]any{"op": "sourceManager", "cmd": "stage", "script": source, "name": workflow.LXMeta(source)["name"], "platforms": info.Platforms}
	for _, key := range []string{"id", "url"} {
		if value := body[key]; value != "" {
			req[key] = value
		}
	}
	data, err := json.Marshal(req)
	if err != nil {
		return true, err
	}
	if err = ctx.Err(); err != nil {
		return true, err
	}
	var reply struct {
		lxValidation
		Error string
	}
	if err = json.Unmarshal(catalogDispatch(ctx, data, nil), &reply); err != nil {
		return true, err
	}
	if reply.Error != "" {
		return true, errors.New(reply.Error)
	}
	*result = reply.lxValidation
	return true, nil
}
