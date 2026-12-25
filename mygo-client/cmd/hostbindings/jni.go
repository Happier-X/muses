package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"muses/mygo-client/internal/contract"
	"os"
	"path/filepath"
	"strings"
)

// 直接从导出声明取参数顺序、位宽及静态调用方式。遇到新类型必须显式支持。
func jniType(expr ast.Expr) string {
	kind := expr.(*ast.SelectorExpr).Sel.Name
	t := map[string]string{"jbyteArray": "ByteArray", "jint": "Int", "jlong": "Long", "jboolean": "Boolean", "jfloat": "Float", "jobject": "java.nio.ByteBuffer"}[kind]
	if t == "" {
		panic(kind)
	}
	return t
}

func jniSources(root string) map[string]string {
	out := map[string]string{}
	for _, name := range []string{"overlay", "catalog", "audio"} {
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, name+"_android.go"), nil, parser.ParseComments)
		if err != nil {
			panic(err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || !strings.HasPrefix(fn.Name.Name, "Java_") {
				continue
			}
			if fn.Doc == nil || !strings.Contains(fn.Doc.List[len(fn.Doc.List)-1].Text, "//export "+fn.Name.Name) {
				panic(fn.Name.Name)
			}
			path := strings.Split(fn.Name.Name, "_")
			n := len(path)
			cls, method := path[n-2], path[n-1]
			if out[cls] == "" {
				head := "package " + strings.Join(path[1:n-2], ".") + "\n\nobject " + cls + " {\n"
				if cls == "OverlayNative" {
					head = strings.TrimSuffix(head, " {\n") + " : SystemThumbnailDecoder() {\n"
				}
				if cls == "PlaybackNative" {
					head += "    var error: String? = null\n"
				}
				switch cls {
				case "MusesPcm":
					for _, action := range contract.OutputActions {
						head += fmt.Sprintf("    const val %s = %d\n", action.Name, action.ID)
					}
				case "PlaybackNative", "OverlayNative", "MusesCatalog":
					head += "    init { System.loadLibrary(\"mygoapp\") }\n"
				default:
					panic(cls)
				}
				out[cls] = head
			}
			params := fn.Type.Params.List
			prefix := ""
			if params[1].Type.(*ast.SelectorExpr).Sel.Name == "jclass" {
				prefix = "@JvmStatic "
			}
			args := []string{}
			for _, p := range params[2:] {
				for _, id := range p.Names {
					typ := jniType(p.Type)
					if typ == "java.nio.ByteBuffer" && id.Name == "bitmap" {
						typ = "android.graphics.Bitmap"
					}
					args = append(args, id.Name+": "+typ)
				}
			}
			ret := ""
			if fn.Type.Results != nil {
				ret = ": " + jniType(fn.Type.Results.List[0].Type)
			}
			out[cls] += fmt.Sprintf("    %sexternal fun %s(%s)%s\n", prefix, method, strings.Join(args, ", "), ret)
		}
	}
	for cls := range out {
		out[cls] += "}\n"
	}
	return out
}

func writeJNI(dir string, app bool) {
	writePlatformSources(dir, app)
	if app {
		writeModule(dir, "AppModules", moduleList(true))
	} else {
		files := map[string]string{}
		renderServices(files, "media")
		files["ScannerFields"] = scanBindings()
		files["OverlayView"] = overlayBindings()
		files["MediaFields"] = mediaFields()
		for name, content := range files {
			writeModule(dir, name, content)
		}
	}
	if app {
		if err := os.WriteFile(filepath.Join(dir, "PcmOutput.kt"), []byte(renderOutput()), 0644); err != nil {
			panic(err)
		}
	}
	if !app {
		if err := os.WriteFile(filepath.Join(dir, "PlayerBindings.kt"), []byte(renderPlayer()), 0644); err != nil {
			panic(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "NotificationBindings.kt"), []byte(renderMedia()), 0644); err != nil {
			panic(err)
		}
	}
	for cls, s := range jniSources(".") {
		if app != strings.HasPrefix(s, "package dev.mygo") {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, cls+".kt"), []byte(s), 0644); err != nil {
			panic(err)
		}
	}
}
