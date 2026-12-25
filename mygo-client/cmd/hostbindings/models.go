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
	if t == reflect.TypeFor[contract.JsonObject]() || t == reflect.TypeFor[contract.JsonArray]() {
		return "kotlinx.serialization.json." + t.Name()
	}
	if t.Kind() == reflect.Interface {
		return "T"
	}
	if strings.HasPrefix(t.Name(), "EditDimResult[") {
		item, _ := t.FieldByName("Items")
		return modelPackage("scrape.editmeta") + ".EditDimResult<" + fieldType(item.Type.Elem(), false, pkg, names) + ">"
	}
	for _, union := range contract.Unions {
		for _, variant := range union.Cases {
			if reflect.TypeOf(variant) == t {
				return modelPackage(union.Package) + "." + union.Name + "." + strings.TrimPrefix(t.Name(), union.Name)
			}
		}
	}
	switch t.Kind() {
	case reflect.Pointer:
		return fieldType(t.Elem(), set, pkg, names) + "?"
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			panic("映射的键须为字符串")
		}
		return "Map<" + fieldType(t.Key(), false, pkg, names) + ", " + fieldType(t.Elem(), false, pkg, names) + ">"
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
		if t.Kind() == reflect.String {
			fmt.Fprintln(w, "@kotlinx.serialization.Serializable")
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
		renderRecord(w, t, t.Name(), pkg, "", names)
	}
	renderRecord(files["scrape.editmeta"], reflect.TypeFor[contract.EditDimResult[any]](), "EditDimResult<T>", "scrape.editmeta", "", names)
	for _, u := range contract.Unions {
		w := files[u.Package]
		fmt.Fprintf(w, "@kotlinx.serialization.Serializable\nsealed interface %s {\n", u.Name)
		for _, variant := range u.Cases {
			t := reflect.TypeOf(variant)
			renderRecord(w, t, strings.TrimPrefix(t.Name(), u.Name), u.Package, u.Name, names)
		}
		fmt.Fprint(w, "}\n\n")
	}
	files["TagSnapshot"] = bytes.NewBufferString(renderTagSnapshot())
	files["LibraryRepository"] = bytes.NewBufferString(repositoryBindings(false))
	renderFacades(files)
	renderStorage(files)
	files["WritebackJson"] = bytes.NewBufferString(snapshotCodec())
	files["OnlineTrackSession"] = bytes.NewBufferString(onlineSessionBindings())
	files["MetadataBridge"] = bytes.NewBufferString(bridgeBindings())
	renderStores(files)
	files["DownloadQueueStore"] = bytes.NewBufferString(renderQueue())
	renderPorts(files)
	renderProviders(files)
	renderReview(files)
	renderProjections(files, names)
	return files
}

func renderRecord(w *bytes.Buffer, t reflect.Type, name, pkg, parent string, names map[reflect.Type]string) {
	indent, inherit := "", ""
	if parent != "" {
		indent, inherit = "    ", " : "+parent
	}
	if t.NumField() == 0 {
		fmt.Fprintf(w, "%s@kotlinx.serialization.Serializable\n%sdata object %s%s\n", indent, indent, name, inherit)
		return
	}
	fmt.Fprintf(w, "%s@kotlinx.serialization.Serializable\n%sdata class %s(\n", indent, indent, name)
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		unique := f.Tag.Get("unique") == "true"
		fmt.Fprintf(w, indent+"    val %s: %s", strings.Split(f.Tag.Get("json"), ",")[0], fieldType(f.Type, unique, pkg, names))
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

	fmt.Fprintf(w, "%s)%s\n\n", indent, inherit)
}
func writeModels(dir string) {
	for pkg, buf := range renderModels() {
		if err := os.WriteFile(filepath.Join(dir, pkg+".kt"), buf.Bytes(), 0644); err != nil {
			panic(err)
		}
	}
	for name, source := range hostSources["core"] {
		if err := os.WriteFile(filepath.Join(dir, name+".kt"), []byte(source), 0644); err != nil {
			panic(err)
		}
	}
}
