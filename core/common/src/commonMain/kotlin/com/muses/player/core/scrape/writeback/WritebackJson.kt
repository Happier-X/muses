package com.muses.player.core.scrape.writeback

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.model.scrape.*
import com.muses.player.core.scrape.GoMetadata
import kotlinx.serialization.json.*

object WritebackJson {
    private val json = Json { encodeDefaults = true; explicitNulls = false }

    private fun convert(stage: String, document: JsonObject, encode: Boolean): String {
        // 大批量歌词快照可能超出单次桥接限制，按记录拆分并保持顺序。
        val key = if (stage == "queue") "items" else "entries"
        val rows = document.getValue(key).jsonArray
        val payload = buildJsonObject {
            put("op", "metadata")
            put("action", "writeback")
            put("stage", stage)
            put("document", document)
            put("encode", encode)
        }.toString().encodeToByteArray()
        if (rows.size > 1 && payload.size > 8 * 1024 * 1024) {
            val parts = rows.chunked((rows.size + 1) / 2).map {
                val part = JsonObject(document + (key to JsonArray(it)))
                json.parseToJsonElement(convert(stage, part, encode)).jsonObject
            }
            val merged = JsonArray(parts.flatMap { it.getValue(key).jsonArray })
            return JsonObject(parts.first() + (key to merged)).toString()
        }
        val result = GoMetadata.request(payload).decodeToString()
        check(result.startsWith("{")) { HostNotice.SnapshotFormat.text }
        return result
    }

    private inline fun <reified T> encode(stage: String, value: T) =
        convert(stage, json.encodeToJsonElement(value).jsonObject, true)

    private inline fun <reified T> decode(stage: String, raw: String?): T? {
        if (raw.isNullOrEmpty()) return null
        val doc = runCatching { json.parseToJsonElement(raw) }.getOrNull() as? JsonObject ?: return null
        if (doc[if (stage == "queue") "items" else "entries"] !is JsonArray) return null
        // 传输失败必须阻止后续写入，避免把已有记录当成空快照覆盖。
        return json.decodeFromString<T>(convert(stage, doc, false))
    }

    fun encodeJournal(journal: RollbackJournal) = encode("journal", journal)
    fun decodeJournal(raw: String?): RollbackJournal? = decode("journal", raw)
    fun encodeQueue(snapshot: ScrapeQueueSnapshot) = encode("queue", snapshot)
    fun decodeQueue(raw: String?): ScrapeQueueSnapshot? = decode("queue", raw)
    fun encodeHistory(snapshot: ScrapeHistorySnapshot) = encode("history", snapshot)
    fun decodeHistory(raw: String?): ScrapeHistorySnapshot? = decode("history", raw)
}
