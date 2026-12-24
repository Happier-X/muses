package main

import (
	"bytes"
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

// 参数按需读取，以便平台先检查访问权限，也避免凭据出现在自动生成的 toString 中。
func renderRoutes(w *bytes.Buffer) {
	w.WriteString("\nsealed interface HostOperation {\n")
	var factory bytes.Buffer
	factory.WriteString("    companion object {\n        fun read(command: String, body: JsonObject): HostOperation = when (command) {\n")
	for _, line := range contract.Routes {
		parts := strings.Fields(line)
		key := parts[0]
		name := strings.ToUpper(key[:1]) + key[1:]
		if len(parts) == 1 {
			fmt.Fprintf(w, "    object %s : HostOperation\n", name)
			fmt.Fprintf(&factory, "            %q -> %s\n", key, name)
			continue
		}
		fmt.Fprintf(&factory, "            %q -> %s(body)\n", key, name)
		fmt.Fprintf(w, "    class %s(private val body: JsonObject) : HostOperation {\n", name)
		for _, field := range parts[1:] {
			k, t, _ := strings.Cut(field, ":")
			raw := fmt.Sprintf("body[%q]", k)
			value := raw + "?.jsonPrimitive?.contentOrNull"
			switch t {
			case "":
				value = "requireNotNull(" + value + ") { \"缺少参数 " + k + "\" }"
			case "?":
			case "0":
				value += ".orEmpty()"
			case "n":
				value += "?.takeIf(String::isNotBlank)"
			case "p":
				value = raw + " as? JsonPrimitive"
			case "b":
				value = raw + "?.jsonPrimitive?.booleanOrNull == true"
			case "f":
				value = "requireNotNull(" + raw + "?.jsonPrimitive?.booleanOrNull) { \"无效的开关状态\" }"
			case "l":
				value = raw + "?.jsonArray.orEmpty().map { it.jsonPrimitive.content }"
			default:
				panic("未知命令参数 " + field)
			}
			fmt.Fprintf(w, "        val %s get() = %s\n", k, value)
		}
		w.WriteString("    }\n")
	}
	factory.WriteString("            else -> error(\"未知的宿主操作\")\n        }\n    }\n}\n")
	w.Write(factory.Bytes())
}
