package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"reflect"
	"strings"
)

// 以原生操作表为唯一的参数来源。宿主保留协程切换和变更通知。
func repositoryBindings(script bool) string {
	names := map[reflect.Type]string{}
	for _, spec := range contract.Models {
		names[reflect.TypeOf(spec.Value)] = spec.Package
	}
	var b strings.Builder
	op := "libraryRepository"
	aliases := map[string]string{"visible": "visibleIds", "untagged": "untaggedIds", "song": "getSong", "songs": "getSongs", "matches": "duplicates", "saveSong": "upsert", "removeSongs": "removeSourceSongs", "sources": "observeSources", "source": "getSource", "saveSource": "upsert", "deleteSource": "deleteById"}
	if script {
		op = "scriptStore"
		aliases = map[string]string{"sync": "applySync", "ids": "builtinIds", "toggle": "setEnabled", "update": "updateBuiltin"}
		b.WriteString(`package com.muses.player.core.lxsdk.store

import com.muses.player.core.data.platform.PlatformDirs
import com.muses.player.core.scrape.NativeApi
import java.io.File
import kotlinx.serialization.json.*

class FileLxScriptStore(
    rootDirProvider: () -> File = { File(PlatformDirs.appDataDir(), "lxscripts") },
    bundledScriptsProvider: () -> List<BundledLxScript> = { BundledLxScripts.load() },
) {
    constructor(rootDir: File) : this({ rootDir }, { emptyList() })
    // 平台目录在依赖注入完成后才可访问。
    private val directory by lazy { rootDirProvider().absolutePath }
    private val bundles by lazy(bundledScriptsProvider)
    private var installed = false
    fun get(id: String) = list().firstOrNull { it.id == id }
`)
	} else {
		b.WriteString(`package com.muses.player.core.data.repository

import com.muses.player.core.model.Song
import com.muses.player.core.scrape.NativeApi
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.*

object GoLibrary : SongRepository, SourceRepository {
    private val songs = MutableStateFlow(0L)
    private val sources = MutableStateFlow(0L)
    val changes = songs.asStateFlow()
    fun sourcesChanged() = sources.update { it + 1 }
    override suspend fun deleteSourceSongs(sourceId: String) { removeSourceSongs(sourceId) }
    private suspend fun <T> io(block: () -> T) = withContext(Dispatchers.IO) { block() }
`)
	}
	for _, m := range contract.NativeMethods {
		if m.Operation != op {
			continue
		}
		cmd := m.Command
		name := aliases[cmd]
		if name == "" {
			name = cmd
		}
		prefix := "suspend "
		var params, args []string
		if script {
			prefix = ""
		} else {
			switch cmd {
			case "visible", "untagged", "playable", "removeSongs", "queue":
			case "sources":
				prefix = "override "
			default:
				prefix = "override suspend "
			}
		}
		init := false
		for _, a := range m.Args {
			value := a.Name
			switch {
			case script && a.Name == "directory":
			case script && a.Name == "bundles":
				if a.Type.Kind() == reflect.Pointer {
					value = "if (installed) null else bundles"
					init = true
				}
			case script && cmd == "sync":
				switch a.Name {
				case "baseline", "selection":
					value = fmt.Sprintf("body.getValue(%q)", a.Name)
				case "entries":
					value = "body[\"scripts\"]"
				case "original":
					value = "body[\"originalScripts\"]"
				}
			case !script && cmd == "matches":
				value = "song." + a.Name
			default:
				if script && value == "expected" {
					value = "expectedSource"
				}
				decl := value + ": " + fieldType(a.Type, false, "", names)
				if script && cmd == "save" {
					decl += map[string]string{"enabled": " = true", "sourceUrl": " = null"}[a.Name]
				}
				params = append(params, decl)
			}
			args = append(args, a.Name+" = "+value)
		}
		call := "NativeApi." + m.Name + "(" + strings.Join(args, ", ") + ")"
		if script {
			if cmd == "sync" {
				params = []string{"body: JsonObject"}
			}
			if init {
				prefix = "@Synchronized "
				call += ".also { installed = true }"
			}
			if cmd == "active" {
				call += ".map { it.getValue(\"id\") to it.getValue(\"source\") }"
			}
		} else {
			switch cmd {
			case "songs", "queue":
				call = "ids.distinct().chunked(128).flatMap { part -> io { NativeApi." + m.Name + "(part) } }"
				if cmd == "songs" {
					call += ".associateBy { it.id }"
				}
			case "matches":
				params = []string{"song: Song"}
				call = "queue(io { " + call + " })"
			case "sources":
				call = "sources.map { io { " + call + " } }"
			case "source":
				call = "io { " + call + ".singleOrNull() }"
			case "saveSong", "saveSource", "deleteSource":
				notify := "sourcesChanged()"
				if cmd == "saveSong" {
					notify = "songs.update { it + 1 }"
				}
				call = "io {\n        check(" + call + ")\n        " + notify + "\n    }"
			case "removeSongs":
				call = "io { " + call + ".also { songs.update { it + 1 } } }"
			default:
				call = "io { " + call + " }"
			}
		}
		fmt.Fprintf(&b, "    %sfun %s(%s) = %s\n", prefix, name, strings.Join(params, ", "), call)
	}
	return b.String() + "}\n"
}
