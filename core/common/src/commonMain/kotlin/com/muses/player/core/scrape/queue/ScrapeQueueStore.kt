package com.muses.player.core.scrape.queue
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import com.muses.player.core.model.scrape.ScrapeQueueItem
import com.muses.player.core.model.scrape.ScrapeQueueSnapshot
import com.muses.player.core.data.store.platformNowIso
import com.muses.player.core.scrape.writeback.WritebackJson
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/**
 * 待刮削队列存储（规格书 = src/features/scrape/queue.ts）。
 *
 * 独立 DataStore key（与曲库存储分离，避免污染曲库存量）；
 * 入队幂等（按 songId 去重，重入只更新 addedAt）；读取时懒清理已删歌曲；
 * 事件广播 → StateFlow/SharedFlow 替换 Web window CustomEvent。
 */
class ScrapeQueueStore(
    private val dataStore: DataStore<Preferences>,
    /** 懒清理需要判定歌曲是否仍在库 */
    private val existingSongIds: suspend () -> Set<String>,
    private val nowIso: () -> String = { platformNowIso() },
) {

    private val key = stringPreferencesKey("scrape_queue")
    private val _updated = MutableSharedFlow<Unit>(extraBufferCapacity = 1)
    val updated: SharedFlow<Unit> = _updated
    private val mutex = Mutex()

    @kotlinx.serialization.Serializable
    private data class Change(val count: Int, val items: List<ScrapeQueueItem>)

    private suspend fun read() = WritebackJson.decodeQueue(dataStore.data.first()[key])?.items.orEmpty()

    private suspend fun change(op: String, ids: Collection<String>) = mutex.withLock {
        val readItems = read()
        val allowed = if (op == "keep") existingSongIds() else ids
        val result = workflow<Change>("records") {
            put("cmd", "queue")
            put("operation", op)
            put("items", payload(readItems))
            put("keys", payload(allowed))
            if (op == "add") put("at", nowIso())
        }
        if (result.count > 0 || op == "add") {
            dataStore.edit { it[key] = WritebackJson.encodeQueue(ScrapeQueueSnapshot(1, result.items)) }
            _updated.tryEmit(Unit)
        }
        result
    }

    suspend fun load() = change("keep", emptyList()).items
    suspend fun contains(songId: String) = read().any { it.songId == songId }
    suspend fun enqueue(songIds: List<String>) = EnqueueResult(change("add", songIds).count)
    suspend fun remove(songIds: List<String>) = RemoveResult(change("remove", songIds).count)
    suspend fun clear() { change("clear", emptyList()) }

    data class EnqueueResult(val added: Int)
    data class RemoveResult(val removed: Int)
}
