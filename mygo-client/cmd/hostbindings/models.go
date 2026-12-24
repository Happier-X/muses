package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"muses/mygo-client/internal/contract"
)

func modelPackage(owner string) string {
	if strings.HasPrefix(owner, "feature.") {
		return "com.muses.player." + owner
	}
	if name, ok := strings.CutPrefix(owner, "client."); ok {
		return "com.muses.player." + name
	}
	return "com.muses.player.core." + owner
}

func fieldType(t reflect.Type, set bool, pkg string, names map[reflect.Type]string) string {
	switch t.Kind() {
	case reflect.Pointer:
		return fieldType(t.Elem(), set, pkg, names) + "?"
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			panic("映射的键须为字符串")
		}
		return "Map<String, " + fieldType(t.Elem(), false, pkg, names) + ">"
	case reflect.Slice:
		container := "List"
		if set {
			container = "Set"
		}
		return container + "<" + fieldType(t.Elem(), false, pkg, names) + ">"
	}
	if owner, ok := names[t]; ok {
		if owner == pkg {
			return t.Name()
		}
		return modelPackage(owner) + "." + t.Name()
	}
	switch t.Kind() {
	case reflect.Bool:
		return "Boolean"
	case reflect.String:
		return "String"
	case reflect.Int32:
		return "Int"
	case reflect.Int64:
		return "Long"
	case reflect.Float64:
		return "Double"
	}
	panic("不支持的字段类型 " + t.String())
}

func renderModels() map[string]*bytes.Buffer {
	names := map[reflect.Type]string{}
	files := map[string]*bytes.Buffer{}
	for _, spec := range contract.Models {
		t := reflect.TypeOf(spec.Value)
		if names[t] != "" {
			panic("重复的模型 " + t.Name())
		}
		names[t] = spec.Package
	}
	for _, spec := range contract.Models {
		t := reflect.TypeOf(spec.Value)
		pkg := spec.Package
		w := files[pkg]
		if w == nil {
			w = &bytes.Buffer{}
			files[pkg] = w
			fmt.Fprintf(w, "package %s\n\n", modelPackage(pkg))
		}
		fmt.Fprintln(w, "@kotlinx.serialization.Serializable")
		if t.Kind() == reflect.String {
			fmt.Fprintf(w, "enum class %s", t.Name())
			withWire := spec.Options[0].Wire != ""
			if withWire {
				fmt.Fprint(w, "(val wire: String)")
			}
			fmt.Fprintln(w, " {")
			for _, item := range spec.Options {
				fmt.Fprintf(w, "    %s", item.Name)
				if withWire {
					fmt.Fprintf(w, "(%q)", item.Wire)
				}
				fmt.Fprintln(w, ",")
			}
			if _, ok := spec.Value.(contract.DownloadStatus); ok {
				fmt.Fprintln(w, "    ;\n    val active: Boolean get() = when (this) {")
				for _, opt := range spec.Options {
					if contract.DownloadStatus(opt.Name).Active() {
						fmt.Fprintf(w, "        %s -> true\n", opt.Name)
					}
				}
				fmt.Fprintln(w, "        else -> false\n    }")
			}
			fmt.Fprint(w, "}\n\n")
			continue
		}
		fmt.Fprintf(w, "data class %s(\n", t.Name())
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			unique := f.Tag.Get("unique") == "true"
			fmt.Fprintf(w, "    val %s: %s", strings.Split(f.Tag.Get("json"), ",")[0], fieldType(f.Type, unique, pkg, names))
			if v := f.Tag.Get("fallback"); v != "" {
				if v == "empty" {
					v = "emptyList()"
					if unique {
						v = "emptySet()"
					}
				}
				fmt.Fprint(w, " = "+v)
			}
			fmt.Fprintln(w, ",")
		}
		fmt.Fprint(w, ")\n\n")
	}
	return files
}
func writeModels(dir string) {
	for pkg, buf := range renderModels() {
		if err := os.WriteFile(filepath.Join(dir, pkg+".kt"), buf.Bytes(), 0644); err != nil {
			panic(err)
		}
	}
}
