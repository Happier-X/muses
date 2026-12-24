package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

func renderScripts() string {
	var w strings.Builder
	w.WriteString(`package com.muses.player.core.lxsdk

import com.dokar.quickjs.QuickJs
import com.dokar.quickjs.binding.*
import com.muses.player.core.lxsdk.crypto.LxCrypto
import com.muses.player.core.lxsdk.http.LxHttpClient
import com.muses.player.core.scrape.*
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.delay

enum class LxAction(val key: String) {
`)
	for _, m := range contract.ScriptMethods {
		fmt.Fprintf(&w, "    %s(%q),\n", m.Action, m.Key)
	}
	w.WriteString(`    ;
    companion object {
        fun fromKey(key: String) = entries.firstOrNull { it.key == key }
    }
}
fun LxSourceDeclaration.supports(action: LxAction) = action.key in actions
fun LxSourceDeclaration.supports(quality: LxQuality) = quality.key in qualitys

data class LxMusicUrl(val url: String, val quality: LxQuality? = null)
typealias LxLyric = com.muses.player.core.model.online.OnlineTrackLyrics

sealed class LxException(message: String, cause: Throwable? = null) : Exception(message, cause) {
`)
	for _, e := range contract.ScriptFailures {
		arg, call := "", ""
		if e.Cause {
			arg = ", cause: Throwable? = null"
			call = ", cause"
		}
		fmt.Fprintf(&w, "    class %s(message: String%s) : LxException(message%s)\n", e.Name, arg, call)
	}
	w.WriteString(`    class Closed : LxException(HostNotice.EngineClosed.text)
}

abstract class ScriptActions {
    protected abstract suspend fun request(action: String, platform: String, rawInfo: String, quality: LxQuality?): String?
`)
	for _, m := range contract.ScriptMethods {
		arg, q, result := "", "null", "value"
		if m.Key == "musicUrl" {
			arg = "quality: LxQuality?, "
			q = "quality"
			result = "LxMusicUrl(value, quality)"
		} else if m.Result != m.Argument {
			result = m.Result + "(value)"
		}
		fmt.Fprintf(&w, `    suspend fun %s(platform: String, %smusicInfoJson: String): %s {
        val raw = request(LxAction.%s.key, platform, musicInfoJson, %s)
        val value = raw?.let { hostResult<%s?>(it) } ?: throw LxException.ScriptRuntimeError(HostNotice.%s.text)
        return %s
    }
`, m.Method, arg, m.Result, m.Action, q, m.Argument, m.Notice, result)
	}
	w.WriteString(`}

internal fun QuickJs.bindScript(http: LxHttpClient, crypto: LxCrypto,
    log: ((String, String) -> Unit)?, pending: (String) -> CompletableDeferred<String?>?,
    initialize: (String?) -> Unit) {
    define("__native") {
`)
	for _, cb := range contract.ScriptCallbacks {
		fn := "function"
		if cb.Async {
			fn = "asyncFunction"
		}
		fmt.Fprintf(&w, "        %s(%q) { args ->\n", fn, cb.Name)
		for i, t := range cb.Inputs {
			fmt.Fprintf(&w, "            val arg%d = args.getOrNull(%d) as? %s\n", i, i, t)
		}
		var body string
		switch cb.Name {
		case "send":
			body = `if (arg0 == "inited") initialize(arg1)`
		case "http":
			body = "http.requestResponseJson(arg0.orEmpty(), arg1)"
		case "sleep":
			body = fmt.Sprintf("delay((arg0?.toLong() ?: 0L).coerceIn(0L, %dL))", contract.ScriptMaxSleep)
		case "resolve":
			body = "arg0?.let(pending)?.complete(arg1)"
		case "reject":
			body = "arg0?.let(pending)?.completeExceptionally(LxException.ScriptRuntimeError(arg1 ?: HostNotice.ScriptExecution.text))"
		case "log":
			body = `log?.invoke(arg0 ?: "log", arg1.orEmpty())`
		default:
			panic(cb.Name)
		}
		fmt.Fprintf(&w, "            %s\n", body)
		if cb.Name != "http" {
			w.WriteString("            null\n")
		}
		w.WriteString("        }\n")
	}
	return w.String() + `        for (method in crypto.methods) function(method) { args -> crypto.invoke(method, args.toList()) }
    }
}
`
}
