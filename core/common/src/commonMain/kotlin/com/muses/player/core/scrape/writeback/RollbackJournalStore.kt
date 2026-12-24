package com.muses.player.core.scrape.writeback

import com.muses.player.core.scrape.workflow
import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import com.muses.player.core.model.scrape.RollbackJournal
import kotlinx.coroutines.flow.first
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json

/**
 * 回滚 journal 持久化（规格书 = src/features/scrape/writeback.ts 的
 * readRollbackJournal / writeRollbackJournal / localStorage.removeItem）。
 *
 * 存储介质替换：localStorage key `muses:scrape-rollback` → DataStore Preferences
 * key `scrape_rollback_journal`（JSON snapshot v1）。上限 200 条由编排层截断。
 */
class RollbackJournalStore(private val dataStore: DataStore<Preferences>) {

    companion object {
        /** Web ROLLBACK_KEY = 'muses:scrape-rollback' */
        private val KEY = stringPreferencesKey("scrape_rollback_journal")
        private val HISTORY = stringPreferencesKey("scrape_rollback_history")
    }

    /** 读当前 journal；坏数据/无数据 → null（Web readRollbackJournal 防御语义） */
    suspend fun read(): RollbackJournal? =
        WritebackJson.decodeJournal(dataStore.data.first()[KEY])

    @kotlinx.serialization.Serializable
    private data class HistoryRow(val index: Int, val confirmed: List<Int>)

    private fun history(current: RollbackJournal?, raw: String?): List<RollbackJournal> {
        val previous = raw?.let { runCatching { Json.decodeFromString<List<String>>(it) }.getOrNull() }.orEmpty()
        val rows = listOfNotNull(current) + previous.mapNotNull(WritebackJson::decodeJournal)
        val plan = workflow<List<HistoryRow>>("journalPlan") {
            put("cmd", "history")
            putJsonArray("rows") {
                rows.forEach { row -> addJsonObject {
                    put("id", row.journalId)
                    put("saved", payload(row.entries.map { it.fileSaved }))
                } }
            }
        }
        return plan.map { item ->
            val journal = rows[item.index]
            journal.copy(entries = item.confirmed.map(journal.entries::get))
        }
    }

    suspend fun write(journal: RollbackJournal) {
        dataStore.edit { prefs ->
            val previous = WritebackJson.decodeJournal(prefs[KEY])
            if (previous != null && previous.journalId != journal.journalId) {
                val archived = history(previous, prefs[HISTORY]).map(WritebackJson::encodeJournal)
                val indices = workflow<List<Int>>("journalPlan") {
                    put("cmd", "archive")
                    put("sizes", payload(archived.map { it.encodeToByteArray().size }))
                }
                prefs[HISTORY] = Json.encodeToString(indices.map(archived::get))
            }
            prefs[KEY] = WritebackJson.encodeJournal(journal)
        }
    }

    suspend fun readHistory(): List<RollbackJournal> = dataStore.data.first().let {
        history(WritebackJson.decodeJournal(it[KEY]), it[HISTORY])
    }

    suspend fun clearIfMatches(journalId: String) = replace(journalId, null, null)

    suspend fun replaceIfUnchanged(expected: RollbackJournal, replacement: RollbackJournal?) =
        replace(expected.journalId, expected, replacement)

    private suspend fun replace(id: String, expected: RollbackJournal?, replacement: RollbackJournal?): Boolean {
        var changed = false
        dataStore.edit { prefs ->
            val current = WritebackJson.decodeJournal(prefs[KEY])
            val decision = workflow<String>("journalPlan") {
                put("cmd", "replace")
                put("current", current?.journalId)
                put("expected", id)
                put("unchanged", expected == null || expected == current)
                put("replacement", replacement != null)
            }
            when (decision) {
                "replace" -> prefs[KEY] = WritebackJson.encodeJournal(requireNotNull(replacement))
                "remove" -> prefs.remove(KEY)
                else -> return@edit
            }
            changed = true
        }
        return changed
    }

    /** Web revertScrapeJournal 尾部的 localStorage.removeItem */
    suspend fun clear() {
        dataStore.edit { prefs ->
            prefs.remove(KEY)
        }
    }
}
