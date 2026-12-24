package com.muses.player.core.model.online

import com.muses.player.core.model.Song
import com.muses.player.core.scrape.*
import kotlinx.coroutines.flow.*
import kotlinx.serialization.json.*

/** 曲目和跨源引用只保存在 Go 会话里。订阅方按需读取当前曲，避免复制整个队列。 */
object OnlineTrackSession {
    private val revision = MutableStateFlow(0L)
    val changes = revision.asStateFlow()

    private fun update(result: Boolean) {
        check(result)
        revision.update { it + 1 }
    }

    fun rememberResolution(original: OnlineTrackRef, resolved: OnlineTrackRef) =
        update(HostApi.Library.onlineReplace(original = original, resolved = resolved))

    fun resolvedReference(ref: OnlineTrackRef): OnlineTrackRef =
        HostApi.Library.onlineResolve(ref)

    fun remember(candidates: List<Song>) {
        candidates.chunked(64).forEach { update(HostApi.Library.onlineRemember(it)) }
    }

    fun exchange(body: JsonObject): JsonObject {
        val result = HostApi.Library.onlineExchange(restore = body["restore"] ?: JsonNull, songIds = body["songIds"] ?: JsonNull)
        if ("restore" in body) revision.update { it + 1 }
        return result
    }

    fun decodeSaved(rows: JsonElement): List<Song> = HostApi.Library.onlineDecode(rows)

    suspend fun find(songId: String) = findAll(listOf(songId))[songId]
    suspend fun findAll(ids: List<String>): Map<String, Song> = buildMap {
        ids.distinct().chunked(64).forEach { putAll(HostApi.Library.onlineFind(it)) }
    }

    fun observe(songId: String): Flow<Song?> = changes.map { find(songId) }.distinctUntilChanged()
    suspend fun size(): Int = HostApi.Library.onlineSize()
    suspend fun clear() = update(HostApi.Library.onlineClear())
}
