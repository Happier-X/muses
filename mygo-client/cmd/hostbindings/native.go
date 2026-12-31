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
    private fun encode(body: JsonObject, checked: Boolean): ByteArray {
        val bytes = body.toString().encodeToByteArray()
        if (checked) require(bytes.size <= GoMetadata.limit) { "请求数据过大，请减少批量处理数量" }
        return bytes
    }
    private inline fun nativeRequest(op: String, command: String? = null, key: String = "cmd",
        checked: Boolean = false, fields: JsonObjectBuilder.() -> Unit = {}): ByteArray =
        encode(buildJsonObject {
            put("op", op)
            if (command != null) put(key, command)
            fields()
        }, checked)

    private fun exchange(bytes: ByteArray) = GoMetadata.request(bytes).decodeToString()
    private fun nativeEnvelope(raw: String) = hostResult<JsonObject>(raw).also { data ->
        data["error"]?.jsonPrimitive?.contentOrNull?.let { error(it) }
    }

    @kotlinx.serialization.Serializable
    private class NativeReply<T>(val value: T, val error: String? = null)

    // 大曲库直接解码为业务对象，仅在解码失败时检查缺少 value 的错误响应。
    private fun <T> readValue(raw: String, serializer: kotlinx.serialization.KSerializer<T>): T {
        val reply = try {
            workflowJson.decodeFromString(NativeReply.serializer(serializer), raw)
        } catch (e: kotlinx.serialization.SerializationException) {
            if ("value" !in nativeEnvelope(raw)) error("数据读写失败")
            throw e
        }
        reply.error?.let { error(it) }
        return reply.value
    }
    private inline fun <reified T> nativeValue(raw: String): T = readValue(raw, kotlinx.serialization.serializer<T>())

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
				// 原生标量直接写入 JSON，复杂对象才需要 Kotlin 序列化器。
				switch strings.TrimSuffix(typ, "?") {
				case "String", "Int", "Long", "Boolean", "kotlinx.serialization.json.JsonObject", "kotlinx.serialization.json.JsonArray":
				default:
					value = "payload(" + value + ")"
				}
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
		// 生成时按 Go 契约选定传输、上限及解码方式。专用回调不经过默认连接。
		options := []string{fmt.Sprintf("%q", op)}
		if m.Command != "" {
			options = append(options, fmt.Sprintf("%q", m.Command))
			if cmd != "cmd" {
				options = append(options, fmt.Sprintf("key = %q", cmd))
			}
		}
		if op == "libraryRepository" || op == "metadata" {
			options = append(options, "checked = true")
		}
		request := "nativeRequest(" + strings.Join(options, ", ") + ")"
		if len(fields) != 0 {
			request += " {\n            " + strings.Join(fields, "\n            ") + "\n        }"
		}
		limit := ""
		switch {
		case m.Name == "insertQueueTask" || m.Name == "queueExecution" || m.Name == "commitQueueFavorites":
			limit = "1048576"
		case op == "downloadTags":
			limit = "GoMetadata.limit"
		}
		if limit != "" {
			// 大任务回退到文件提交，避免把整段歌词塞进受限回调。
			if !strings.HasSuffix(typ, "?") || custom {
				panic("缺少超限回退 " + m.Name)
			}
			request += ".takeIf { it.size <= " + limit + " }"
			fmt.Fprintf(out, "    fun %s(%s): %s =\n        %s?.let { nativeValue<%s>(exchange(it)) }\n", m.Name, strings.Join(params, ", "), typ, request, typ)
			continue
		}
		response := "exchange(" + request + ")"
		if custom {
			response = "send(" + request + ").decodeToString()"
		}
		var result string
		switch op {
		case "probe":
			result = "send(" + request + ").singleOrNull() == 1.toByte()"
		case "scriptStore", "libraryRepository", "downloadQueue", "downloadCache":
			result = "nativeValue(" + response + ")"
		case "sourceManager":
			result = "nativeEnvelope(" + response + ")"
		default:
			result = "hostResult(" + response + ")"
		}
		fmt.Fprintf(out, "    %sfun %s(%s): %s =\n        %s\n", prefix, m.Name, strings.Join(params, ", "), typ, result)
	}
	out.WriteString("}\n")
}
