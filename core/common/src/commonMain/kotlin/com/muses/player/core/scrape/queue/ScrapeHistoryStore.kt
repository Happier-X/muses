package com.muses.player.core.scrape.queue
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import com.muses.player.core.model.scrape.ScrapeHistoryEntry
import com.muses.player.core.model.scrape.ScrapeHistorySnapshot
import com.muses.player.core.data.store.platformNowIso
import com.muses.player.core.scrape.writeback.WritebackJson
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.first

/**
 * 刮削历史存储（规格书 = src/features/scrape/history.ts）。
 *
 * 记录每次写回的成功/失败与失败原因，供刮削「历史」弹层展示。
 * 版本化 snapshot + 滚动清理（按 at 倒序保留最新 200 条）+ 事件广播，
 * 存储模式与 [ScrapeQueueStore] 保持一致；条目自带歌名快照，删歌后仍可展示。
 */
class ScrapeHistoryStore(
    private val dataStore: DataStore<Preferences>,
    private val nowIso: () -> String = { platformNowIso() },
) {

    companion object {
        /** Web SCRAPE_HISTORY_KEY = 'muses:scrape-history' */
        private val KEY = stringPreferencesKey("scrape_history")
        private const val SNAPSHOT_VERSION = 1

        /** Web MAX_HISTORY_ENTRIES：滚动清理上限 */
        const val MAX_ENTRIES: Int = 200

        /** Web genId 降级分支风格：时间戳（ISO）+ 批内序号 + 随机段保证批内唯一 */
    }

    private val _updated = MutableSharedFlow<Unit>(extraBufferCapacity = 1)
    val updated: SharedFlow<Unit> = _updated

    private fun sorted(raw: String?, added: List<ScrapeHistoryEntry>): List<ScrapeHistoryEntry> =
        workflow("records") {
            put("cmd", "history")
            put("items", payload(WritebackJson.decodeHistory(raw)?.entries.orEmpty()))
            if (added.isNotEmpty()) {
                put("append", payload(added))
                put("limit", MAX_ENTRIES)
                put("at", nowIso())
            }
        }

    suspend fun load() = sorted(dataStore.data.first()[KEY], emptyList())

    suspend fun append(entries: List<ScrapeHistoryEntry>) {
        if (entries.isEmpty()) return
        dataStore.edit { it[KEY] = WritebackJson.encodeHistory(ScrapeHistorySnapshot(1, sorted(it[KEY], entries))) }
        _updated.tryEmit(Unit)
    }

    suspend fun clear() {
        if (load().isEmpty()) return
        dataStore.edit { it[KEY] = WritebackJson.encodeHistory(ScrapeHistorySnapshot(1, emptyList())) }
        _updated.tryEmit(Unit)
    }
}
