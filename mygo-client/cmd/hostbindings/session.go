package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

// 仅改变播放会话的命令发送变更通知。读取批次和写入批次共用大小限制。
func onlineSessionBindings() string {
	var b strings.Builder
	b.WriteString(`package com.muses.player.core.model.online

import com.muses.player.core.model.Song
import com.muses.player.core.scrape.HostApi
import kotlinx.serialization.json.*
import kotlinx.coroutines.flow.*

object OnlineTrackSession {
    private const val batchSize = 64
    private val revision = MutableStateFlow(0L)
    val changes = revision.asStateFlow()
    private fun notify(ok: Boolean) {
        check(ok)
        revision.update { it + 1 }
    }
    suspend fun find(songId: String) = findAll(listOf(songId))[songId]
    fun observe(songId: String) = changes.map { find(songId) }.distinctUntilChanged()
`)
	for _, m := range contract.Methods {
		if m.Stage != "onlineSession" {
			continue
		}
		op := "HostApi." + m.Domain() + "." + m.Name
		var decl, body string
		switch m.Command {
		case "remember":
			decl = "fun remember(candidates: List<Song>)"
			body = "candidates.chunked(batchSize).forEach { notify(" + op + "(it)) }"
		case "find":
			decl = "suspend fun findAll(ids: List<String>): Map<String, Song>"
			body = "buildMap { ids.distinct().chunked(batchSize).forEach { putAll(" + op + "(it)) } }"
		case "replace":
			decl = "fun rememberResolution(original: OnlineTrackRef, resolved: OnlineTrackRef)"
			body = "notify(" + op + "(original, resolved))"
		case "resolve":
			decl = "fun resolvedReference(ref: OnlineTrackRef)"
			body = op + "(ref)"
		case "clear":
			decl = "suspend fun clear()"
			body = "notify(" + op + "())"
		case "size":
			decl = "suspend fun size()"
			body = op + "()"
		case "decode":
			decl = "fun decodeSaved(rows: JsonElement)"
			body = op + "(rows)"
		case "exchange":
			decl = "fun exchange(body: JsonObject)"
			var args []string
			for _, p := range m.Params() {
				args = append(args, fmt.Sprintf("body[%q] ?: JsonNull", p.Key))
			}
			body = op + "(" + strings.Join(args, ", ") + ").also { if (\"restore\" in body) notify(true) }"
		default:
			panic(m.Name)
		}
		fmt.Fprintf(&b, "    %s =\n        %s\n", decl, body)
	}
	return b.String() + "}\n"
}

func bridgeBindings() string {
	return fmt.Sprintf(`package com.muses.player.core.scrape

import kotlinx.serialization.json.*

object GoMetadata {
    const val limit = %d
    lateinit var request: (ByteArray) -> ByteArray
    internal fun encode(body: JsonObject) = workflowJson.encodeToString(JsonObject.serializer(), body).encodeToByteArray()
    fun call(action: String, body: JsonObjectBuilder.() -> Unit): String {
        val data = encode(buildJsonObject {
            put("op", "metadata")
            put("action", action)
            body()
        })
        require(data.size <= limit) { HostNotice.SongTooLarge.text }
        return request(data).decodeToString()
    }
}

internal fun bindHost(binding: String, extra: (JsonObjectBuilder.() -> Unit)? = null,
    arguments: JsonObjectBuilder.() -> Unit) = GoMetadata.call("workflow") {
        put("stage", "binding")
        put("binding", binding)
        put("arguments", buildJsonObject(arguments))
        extra?.let { put("extra", buildJsonObject(it)) }
    }.also { check(it != %q) { HostNotice.BridgeMismatch.text } }
`, contract.CatalogInputLimit, "\""+contract.BindingError+"\"")
}
