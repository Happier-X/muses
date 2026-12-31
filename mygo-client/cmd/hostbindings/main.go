// 根据 MyGo 的命令定义生成宿主接口，业务代码只传入具名参数。
package main

import (
	"bytes"
	"fmt"
	"muses/mygo-client/internal/contract"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

var types = map[string]string{"x": "fields", "s": "String", "n": "Number", "b": "Boolean", "j": "JsonElement"}

func requestArgument(t reflect.Type, key string) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
		return "collectionArgument(" + key + ")"
	}
	return "payload(" + key + ")"
}

func render(specs []contract.Method) []byte {
	var out bytes.Buffer
	out.WriteString(`package com.muses.player.core.scrape

import kotlinx.serialization.json.*

// 仅嵌入序列化器生成的完整集合，避免为每个元素再构造 JSON 节点。
@OptIn(kotlinx.serialization.ExperimentalSerializationApi::class)
private inline fun <reified T> collectionArgument(value: T): JsonElement =
    if (value == null) JsonNull else JsonUnquotedLiteral(workflowJson.encodeToString(value))

object HostApi {
`)
	names := map[reflect.Type]string{}
	for _, spec := range contract.Models {
		names[reflect.TypeOf(spec.Value)] = spec.Package
	}
	seen := map[string]bool{}
	domains := map[string]*bytes.Buffer{}
	var order []string
	for _, m := range specs {
		if seen[m.Name] {
			panic("重复的接口 " + m.Name)
		}
		seen[m.Name] = true
		// 下载任务只能通过事务入口提交，避免生成绕过阶段校验的直接调用。
		if m.Stage == "taskFlow" && m.Result == reflect.TypeFor[contract.DownloadTask]() {
			continue
		}
		var params, values []string
		extra := ""
		for _, field := range m.Params() {
			k, t := field.Key, field.Kind
			if t == "x" {
				params = append(params, k+": JsonObjectBuilder.() -> Unit")
				extra = ", " + k
				continue
			}
			typ, value := types[t], k
			if input := contract.Inputs[m.Name+"."+k]; input != nil {
				if t != "j" {
					panic("非文档参数 " + k)
				}
				typ = fieldType(input, input.Implements(reflect.TypeFor[interface{ IsSet() }]()), "scrape", names)
				value = requestArgument(input, k)
			} else if t != "j" {
				if !field.Required {
					typ += "?"
				}
				value = "JsonPrimitive(" + k + ")"
			}
			params = append(params, k+": "+typ)
			values = append(values, fmt.Sprintf("put(%q, %s)", k, value))
		}
		call := fmt.Sprintf("bindHost(%q%s) { %s }", m.ID(), extra, strings.Join(values, "; "))
		if m.Result != nil {
			typ := fieldType(m.Result, m.Result.Implements(reflect.TypeFor[interface{ IsSet() }]()), "scrape", names)
			call = "hostResult<" + typ + ">(" + call + ")"
		}
		domain := m.Domain()
		if domains[domain] == nil {
			domains[domain] = &bytes.Buffer{}
			order = append(order, domain)
		}
		fmt.Fprintf(domains[domain], "        fun %s(%s) =\n            %s\n", m.Name, strings.Join(params, ", "), call)
	}
	for _, d := range order {
		fmt.Fprintf(&out, "    object %s {\n%s    }\n", d, domains[d])
	}
	out.WriteString("}\n")
	renderNative(&out, names)
	renderRoutes(&out)
	out.WriteString("\nenum class HostNotice(val text: String) {\n")
	for _, item := range contract.Notices {
		fmt.Fprintf(&out, "    %s(%q),\n", item.Key, item.Text)
	}
	out.WriteString("    ;\n    fun fail(): Nothing = error(text)\n    fun detail(e: Throwable) = e.message ?: text\n}\n")
	out.WriteString(`
fun installNotice(status: Int): String = when (status) {
`)
	for _, item := range contract.InstallResults {
		fmt.Fprintf(&out, "    %d -> HostNotice.%s.text\n", item.Status, item.Notice)
	}
	out.WriteString(`    else -> "安装失败（$status）"
}

`)
	return out.Bytes()
}
func main() {
	path := os.Args[1]
	if len(os.Args) == 4 && os.Args[2] == "adapters" {
		writeAdapters(path, os.Args[3])
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		panic(err)
	}
	if len(os.Args) == 3 && os.Args[2] == "jni" {
		writeJNI(filepath.Dir(path), false)
		return
	}
	if len(os.Args) == 3 && os.Args[2] == "android" {
		writeJNI(filepath.Dir(path), true)
		if err := os.WriteFile(path, renderPlatform(), 0644); err != nil {
			panic(err)
		}
		return
	}
	writeModels(filepath.Dir(path))
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "LxQuality.kt"), renderQualities(), 0644); err != nil {
		panic(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "SettingBindings.kt"), renderSettings(), 0644); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, render(contract.Methods), 0644); err != nil {
		panic(err)
	}
}
