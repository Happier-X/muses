package com.muses.player.core.scrape.queue
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import com.muses.player.core.model.scrape.ScrapeHistoryEntry
import com.muses.player.core.data.store.platformNowIso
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

    private val key = stringPreferencesKey("scrape_history")
    private val updates = MutableSharedFlow<Unit>(extraBufferCapacity = 1)
    val updated: SharedFlow<Unit> = updates

    suspend fun load() = hostResult<List<ScrapeHistoryEntry>>(
        HostApi.scrapeHistory(dataStore.data.first()[key], JsonNull, null, false)
    )

    suspend fun append(entries: List<ScrapeHistoryEntry>) {
        if (entries.isNotEmpty()) change(entries)
    }

    suspend fun clear() = change(null)

    private suspend fun change(entries: List<ScrapeHistoryEntry>?) {
        var changed = false
        dataStore.edit { prefs ->
            val next = hostResult<JsonObject?>(HostApi.scrapeHistory(
                prefs[key], payload(entries), entries?.let { nowIso() }, entries == null
            )) ?: return@edit
            prefs[key] = next.toString()
            changed = true
        }
        if (changed) updates.tryEmit(Unit)
    }
}
