package main

import (
	"bytes"
	"fmt"
	"muses/mygo-client/internal/contract"
	"reflect"
	"strings"
)

// 目录、脚本等操作返回带 value 的信封，传输和播放回调由平台提供。
func renderNative(out *bytes.Buffer, names map[reflect.Type]string) {
	out.WriteString(`
object NativeApi {
    private fun nativeEnvelope(raw: String) = hostResult<JsonObject>(raw).also { data ->
        data["error"]?.jsonPrimitive?.contentOrNull?.let { error(it) }
    }
    private inline fun <reified T> nativeValue(raw: String): T =
        workflowJson.decodeFromJsonElement(nativeEnvelope(raw)["value"] ?: error("数据读写失败"))

`)
	seen := map[string]bool{}
	for _, m := range contract.NativeMethods {
		if seen[m.Name] {
			panic("重复原生方法 " + m.Name)
		}
		seen[m.Name] = true
		op := m.Operation
		cmd := "cmd"
		custom := m.Async() || op == "parseLyrics" || op == "listening"
		if op == "transferAudio" || op == "listening" || op == "metadata" {
			cmd = "action"
		}
		var params, fields []string
		if custom {
			callback := "send: (ByteArray) -> ByteArray"
			if m.Async() {
				callback = "send: suspend (ByteArray) -> ByteArray"
			}
			params = append(params, callback)
		}
		if m.Command != "" {
			fields = append(fields, fmt.Sprintf("put(%q, %q)", cmd, m.Command))
		}
		keys := map[string]bool{"op": true, cmd: m.Command != ""}
		for _, a := range m.Args {
			if keys[a.Name] {
				panic("重复参数 " + a.Name)
			}
			keys[a.Name] = true
			typ := "JsonElement?"
			value := a.Name
			if a.Type != nil {
				typ = fieldType(a.Type, false, "scrape", names)
				value = "payload(" + value + ")"
			}
			put := fmt.Sprintf("put(%q, %s)", a.Name, value)
			if strings.HasSuffix(typ, "?") {
				put = "if (" + a.Name + " != null) " + put
			}
			fields = append(fields, put)
			params = append(params, a.Name+": "+typ)
		}
		typ := "JsonElement"
		if m.Result != nil {
			typ = fieldType(m.Result, m.Result.Implements(reflect.TypeFor[interface{ IsSet() }]()), "scrape", names)
		}
		prefix := ""
		if m.Async() {
			prefix = "suspend "
		}
		fmt.Fprintf(out, "    %sfun %s(%s): %s {\n", prefix, m.Name, strings.Join(params, ", "), typ)
		fmt.Fprintf(out, "        val bytes = buildJsonObject {\n            put(\"op\", %q)\n            %s\n        }.toString().encodeToByteArray()\n", op, strings.Join(fields, "\n            "))
		// 单条任务携带大段歌词时仍走同目录临时文件，不突破回调大小限制。
		if m.Name == "insertQueueTask" || m.Name == "queueExecution" || m.Name == "commitQueueFavorites" {
			out.WriteString("        if (bytes.size > 1048576) return null\n")
		}
		if op == "downloadTags" {
			out.WriteString("        if (bytes.size > GoMetadata.limit) return null\n")
		}
		if op == "libraryRepository" || op == "metadata" {
			out.WriteString("        require(bytes.size <= GoMetadata.limit) { \"请求数据过大，请减少批量处理数量\" }\n")
		}
		send := "GoMetadata.request"
		if custom {
			send = "send"
		}
		if op == "probe" {
			out.WriteString("        return send(bytes).singleOrNull() == 1.toByte()\n    }\n")
			continue
		}
		fmt.Fprintf(out, "        val response = %s(bytes).decodeToString()\n", send)
		switch op {
		case "scriptStore", "libraryRepository", "downloadQueue", "downloadTags":
			out.WriteString("        return nativeValue(response)\n")
		case "sourceManager":
			out.WriteString("        return nativeEnvelope(response)\n")
		default:
			out.WriteString("        return hostResult(response)\n")
		}
		out.WriteString("    }\n")
	}
	out.WriteString("}\n")
}
