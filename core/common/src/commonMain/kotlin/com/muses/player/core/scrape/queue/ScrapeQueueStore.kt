package com.muses.player.core.scrape.queue
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import com.muses.player.core.model.scrape.ScrapeQueueItem
import com.muses.player.core.data.store.platformNowIso
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.first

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
    @kotlinx.serialization.Serializable
    private data class Change(val count: Int, val items: List<ScrapeQueueItem>, val save: JsonObject? = null)

    private suspend fun change(op: String, ids: Collection<String>): Change {
        val keys = payload(if (op == "keep") existingSongIds() else ids)
        lateinit var result: Change
        dataStore.edit { prefs ->
            result = hostResult(HostApi.scrapeQueue(op, prefs[key], keys, if (op == "add") nowIso() else null, null))
            result.save?.let { prefs[key] = it.toString() }
        }
        if (result.save != null) _updated.tryEmit(Unit)
        return result
    }

    suspend fun load() = change("keep", emptyList()).items
    suspend fun contains(songId: String) = hostResult<Boolean>(HostApi.scrapeQueue("contains", dataStore.data.first()[key], JsonNull, null, songId))
    suspend fun enqueue(songIds: List<String>) = EnqueueResult(change("add", songIds).count)
    suspend fun remove(songIds: List<String>) = RemoveResult(change("remove", songIds).count)
    suspend fun clear() { change("clear", emptyList()) }

    data class EnqueueResult(val added: Int)
    data class RemoveResult(val removed: Int)
}
