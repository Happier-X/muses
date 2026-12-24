package com.muses.player.core.model.online

import com.muses.player.core.model.Song
import com.muses.player.core.scrape.*
import kotlinx.coroutines.flow.*
import kotlinx.serialization.json.*

/** 曲目和跨源引用只保存在 Go 会话里。订阅方按需读取当前曲，避免复制整个队列。 */
object OnlineTrackSession {
    private val revision = MutableStateFlow(0L)
    val changes = revision.asStateFlow()

    private fun update(result: String) {
        check(hostResult<Boolean>(result))
        revision.update { it + 1 }
    }

    fun rememberResolution(original: OnlineTrackRef, resolved: OnlineTrackRef) =
        update(HostApi.onlineReplace(payload(original), payload(resolved)))

    fun resolvedReference(ref: OnlineTrackRef): OnlineTrackRef =
        hostResult(HostApi.onlineResolve(payload(ref)))

    fun remember(candidates: List<Song>) {
        candidates.chunked(64).forEach { update(HostApi.onlineRemember(payload(it))) }
    }

    fun exchange(body: JsonObject): JsonObject {
        val result = hostResult<JsonObject>(HostApi.onlineExchange(body["restore"] ?: JsonNull, body["songIds"] ?: JsonNull))
        if ("restore" in body) revision.update { it + 1 }
        return result
    }

    fun decodeSaved(rows: JsonElement): List<Song> = hostResult(HostApi.onlineDecode(rows))

    suspend fun find(songId: String) = findAll(listOf(songId))[songId]
    suspend fun findAll(ids: List<String>): Map<String, Song> = buildMap {
        ids.distinct().chunked(64).forEach { putAll(hostResult(HostApi.onlineFind(payload(it)))) }
    }

    fun observe(songId: String): Flow<Song?> = changes.map { find(songId) }.distinctUntilChanged()
    suspend fun size(): Int = hostResult(HostApi.onlineSize())
    suspend fun clear() = update(HostApi.onlineClear())
}
