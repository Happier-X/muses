package main

import (
	"fmt"
	"muses/mygo-client/internal/syncpolicy"
	"strings"
)

// 同步只投影允许的设置。客户端和宿主使用同一份字段、类型和范围约束。
func syncBindings() string {
	var get, set strings.Builder
	for _, key := range syncpolicy.Keys {
		kind, read := "boolean", "boolean"
		if syncpolicy.Valid(key, "") {
			kind, read = "string", "content"
		} else if !syncpolicy.Valid(key, false) {
			panic(key)
		}
		fmt.Fprintf(&get, "        if (%q in keys) prefs[%sPreferencesKey(%q)]?.let { put(%q, it) }\n", key, kind, key, key)
		fmt.Fprintf(&set, "    patch[%q]?.let { this[%sPreferencesKey(%q)] = it.jsonPrimitive.%s }\n", key, kind, key, read)
	}
	return `package com.muses.player.sync

import androidx.datastore.preferences.core.*
import com.muses.player.core.scrape.HostApi
import kotlinx.serialization.json.*

internal fun MutablePreferences.applyPreferences(keys: List<String>, body: JsonObject) {
    val prefs = this
    val previous = buildJsonObject {
` + get.String() + `    }
    val patch = HostApi.Storage.syncPlanPreferences(body.getValue("originalPreferences"), previous, body.getValue("preferences"))
` + set.String() + "}\n"
}
