package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

// 桌面和安卓共用命令执行入口。路由参数只声明一次，敏感值不进入 Go 请求文档。
func renderDispatch() string {
	services := map[string]string{
		"runtime": "online.runtimeState", "stageScript": "online.stage", "rename": "online.rename", "delete": "online.delete",
		"import": "online.confirmImport", "enabled": "online.setEnabled", "builtins": "online.setBuiltins", "readBuiltins": "online.builtinSettings",
		"storeRecommendations": "store.store", "editor": "store.configuration", "recommendations": "store.saveConfiguration", "readRecommendations": "store.configuration",
		"downloadSnapshot": "downloads().snapshot", "downloads": "downloads().act", "downloadSettings": "downloads().preferences",
	}
	var args, cases strings.Builder
	for _, s := range contract.Routes {
		fields := strings.Fields(s)
		name := fields[0]
		cls := strings.ToUpper(name[:1]) + name[1:]
		kind := ""
		if len(fields) > 1 {
			kind = "is "
		}
		var values, types []string
		for _, f := range fields[1:] {
			k, t, _ := strings.Cut(f, ":")
			param := "String"
			switch t {
			case "?", "n":
				param += "?"
			case "b", "f":
				param = "Boolean"
			case "l":
				param = "List<String>"
			case "p":
				param = "JsonPrimitive?"
			}
			types = append(types, param)
			arg := "op." + k
			if name == "downloadSettings" && k == "action" {
				arg = "if (android) op.action else requireNotNull(op.action) { HostNotice.MissingAction.text }"
			}
			values = append(values, arg)
		}
		var call string
		if name == "onlineTracks" || name == "sync" {
			owner := map[string]string{"onlineTracks": "catalog().onlineTracks", "sync": "sync().request"}[name]
			call = "onHost { " + owner + "(body) }"
		} else if name == "candidates" {
			call = "onHost { catalog().favoriteCandidates(op.pageIds, favorites()) }"
		} else if name == "favorite" || name == "enqueue" {
			purpose, missing, operation := "selection", "TrackExpired", "if (\"liked\" in body) saved.commitSelection(song, body) else saved.selectionData(listOf(song))"
			if name == "enqueue" {
				purpose, missing, operation = "download", "TrackRefresh", "downloads().enqueue(song)"
			}
			call = fmt.Sprintf(`onHost {
            val saved = favorites()
            val song = catalog().lookup(op.songId, saved, android, %q) { history(op.songId) } ?: HostNotice.%s.fail()
            %s
        }`, purpose, missing, operation)
		} else if service, ok := services[name]; ok {
			switch name {
			case "editor":
				values = append(values, "includeKey = trusted")
			case "downloads", "downloadSettings":
				values = append(values, "authorize")
			}
			call = "onHost { " + service + "(" + strings.Join(values, ", ") + ") }"
		} else {
			fmt.Fprintf(&args, "        on%s: (suspend (%s) -> JsonObject)? = null,\n", cls, strings.Join(types, ", "))
			call = "on" + cls + "?.invoke(" + strings.Join(values, ", ") + ") ?: HostNotice.HostOperation.fail()"
			if name == "deleteWithSongs" {
				call = "onHost { online.delete(op.id); " + call + " }"
			}
			if name == "credential" {
				call = "onHost { require(trusted && (android || verb == \"POST\")) { HostNotice.ClientOnly.text }; " + call + " }"
			}
		}
		fmt.Fprintf(&cases, "        %sHostOperation.%s -> %s\n", kind, cls, call)
	}
	return `package com.muses.player.download

import com.muses.player.core.scrape.*
import com.muses.player.core.data.repository.RecommendationStorage
import com.muses.player.core.lxsdk.store.LxSourceManager
import com.muses.player.core.model.download.DownloadTarget
import kotlinx.serialization.json.*
import kotlinx.coroutines.*

class HostCommand(path: String, val body: JsonObject, private val verb: String? = null) {
    private val android = verb == null
    private val route = HostApi.Bridge.hostRoute(path = path, android = android, verb = verb,
        enabled = "enabled" in body, hasConfig = "baseUrl" in body,
        operation = (body["action"] as? JsonPrimitive)?.contentOrNull,
        cleanup = (body["cleanup"] as? JsonPrimitive)?.booleanOrNull)
    val operation = HostOperation.read(route.command ?: error(requireNotNull(route.error)), body)

    private suspend fun onHost(call: suspend () -> JsonObject) =
        if (android) withContext(Dispatchers.IO) { call() } else call()

    suspend fun dispatch(
        online: LxSourceManager, downloads: () -> MyGoDownloads, store: RecommendationStorage,
        trusted: Boolean, catalog: () -> com.muses.player.feature.shell.di.MyGoCatalog,
        favorites: () -> com.muses.player.core.data.repository.FavoriteSongsStore,
        history: suspend (String) -> com.muses.player.core.model.Song?,
        sync: () -> com.muses.player.sync.SyncStorage,
        authorize: suspend (DownloadTarget) -> Boolean = { true },
` + args.String() + `    ): JsonObject = when (val op = operation) {
` + cases.String() + `    }
}
`
}
