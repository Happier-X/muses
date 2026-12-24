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

func render(specs []contract.Method) []byte {
	var out bytes.Buffer
	out.WriteString("package com.muses.player.core.scrape\n\nimport kotlinx.serialization.json.*\n\nobject HostApi {\n")
	names := map[reflect.Type]string{}
	for _, spec := range contract.Models {
		names[reflect.TypeOf(spec.Value)] = spec.Package
	}
	seen := map[string]bool{}
	for _, m := range specs {
		if seen[m.Name] {
			panic("重复的接口 " + m.Name)
		}
		seen[m.Name] = true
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
				value = "payload(" + k + ")"
			} else if t != "j" {
				typ += "?"
				value = "JsonPrimitive(" + k + ")"
			}
			params = append(params, k+": "+typ)
			values = append(values, value)
		}
		call := fmt.Sprintf("bindHost(%q, listOf(%s)%s)", m.ID(), strings.Join(values, ", "), extra)
		if m.Result != nil {
			typ := fieldType(m.Result, m.Result.Implements(reflect.TypeFor[interface{ IsSet() }]()), "scrape", names)
			call = "hostResult<" + typ + ">(" + call + ")"
		}
		fmt.Fprintf(&out, "    fun %s(%s) =\n        %s\n", m.Name, strings.Join(params, ", "), call)
	}
	out.WriteString("}\n")
	renderNative(&out, names)
	renderRoutes(&out)
	return out.Bytes()
}
func main() {
	path := os.Args[1]
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		panic(err)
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
