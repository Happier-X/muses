package main

import (
	"bytes"
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

// 由命令字段推导回调类型和参数顺序。平台只提供服务引用和受权限控制的操作。
func renderDispatch(w *bytes.Buffer) {
	type entry struct {
		name   string
		fields []string
	}
	routes := map[string]entry{}
	for _, s := range contract.Routes {
		f := strings.Fields(s)
		routes[f[0]] = entry{strings.ToUpper(f[0][:1]) + f[0][1:], f[1:]}
	}
	groups := []struct {
		name     string
		commands []string
	}{
		{"shared", []string{"runtime", "stageScript", "rename", "delete", "deleteWithSongs", "import", "enabled", "builtins", "readBuiltins", "storeRecommendations", "editor", "recommendations", "readRecommendations", "downloadSnapshot", "downloads", "downloadSettings"}},
		{"client", []string{"sync", "scrape", "scrapeSnapshot", "review", "enqueue", "favorite", "onlineTracks", "candidates", "credential", "queueTrack", "playbackSource", "lyrics", "untagged", "playbackSettings", "pickDirectory", "deleteWithSongs"}},
	}
	for _, g := range groups {
		var args, body bytes.Buffer
		client := g.name == "client"
		if client {
			args.WriteString("    fallback: suspend () -> JsonObject,\n")
		}
		for _, cmd := range g.commands {
			r := routes[cmd]
			if r.name == "" {
				panic(cmd)
			}
			method := "on" + r.name
			var types, values []string
			for _, arg := range r.fields {
				k, t, _ := strings.Cut(arg, ":")
				typ := "String"
				switch t {
				case "?", "n":
					typ += "?"
				case "b", "f":
					typ = "Boolean"
				case "l":
					typ = "List<String>"
				case "p":
					typ = "JsonPrimitive?"
				}
				types = append(types, typ)
				values = append(values, k)
			}
			fallback := ""
			if client {
				fallback = "? = null"
			}
			fmt.Fprintf(&args, "    %s: (suspend (%s) -> JsonObject)%s,\n", method, strings.Join(types, ", "), fallback)
			cond := ""
			if len(r.fields) > 0 {
				cond = "is "
			}
			invoke := method + "(" + strings.Join(values, ", ") + ")"
			if client {
				invoke = method + "?.invoke(" + strings.Join(values, ", ") + ") ?: fallback()"
			}
			fmt.Fprintf(&body, "    %sHostOperation.%s -> %s\n", cond, r.name, invoke)
		}
		other := "HostNotice.HostOperation.fail()"
		if client {
			other = "fallback()"
		}
		fmt.Fprintf(w, "\nsuspend fun HostOperation.%sDispatch(\n%s): JsonObject = when (this) {\n%s    else -> %s\n}\n", g.name, args.String(), body.String(), other)
	}
}
