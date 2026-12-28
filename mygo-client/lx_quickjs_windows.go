package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/fastschema/qjs"
	workflow "muses/mygo-client/internal/metadata"
)

// 导入预检和列表展示只需要初始化声明。初始化依赖网络、定时器或宿主工具时交给完整运行环境。
const lxProbeBridge = `
(() => {
  let payload = "", unsupported = false;
  const native = {
    log() {},
    send(event, data) { if (event === "inited") payload = data; }
  };
  globalThis.__native = new Proxy(native, {
    get(target, name) {
      if (Object.hasOwn(target, name)) return target[name];
      unsupported = true;
      throw new Error("需要宿主能力");
    }
  });
  Object.defineProperty(globalThis, "__musesDeclaration", {
    value: () => unsupported ? "" : payload
  });
})();`

// 只共享编译后的 WebAssembly 模块，脚本全局变量和堆不跨预检复用。
func inspectLxScript(ctx context.Context, source string) (info *workflow.LXCapabilities, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(source) > maxLxScriptBytes {
		return nil, errors.New("脚本超过 2 MiB")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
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
	for _, part := range []struct{ file, code string }{
		{"environment.js", lxProbeBridge + workflow.LXBootstrap(source)},
		{"source.js", source},
	} {
		v, err := vm.Eval(part.file, qjs.Code(part.code))
		if err != nil {
			return nil, ctx.Err()
		}
		v.Free()
	}
	v, err := vm.Eval("declaration.js", qjs.Code("globalThis.__musesDeclaration()"))
	if err != nil {
		return nil, ctx.Err()
	}
	defer v.Free()
	if !v.IsString() {
		return nil, nil
	}
	raw := v.String()
	if len(raw) > maxLxScriptBytes || !json.Valid([]byte(raw)) {
		return nil, nil
	}
	return workflow.LXDeclaredCapabilities(raw), ctx.Err()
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
