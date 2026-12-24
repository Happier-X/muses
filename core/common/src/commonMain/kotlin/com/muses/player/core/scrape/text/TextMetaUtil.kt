package com.muses.player.core.scrape.text

import com.muses.player.core.model.scrape.*
import com.muses.player.core.scrape.GoMetadata
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.*

fun isBlank(value: String?): Boolean = value.isNullOrBlank()

internal inline fun <reified T, reified Q> match(stage: String, query: Q, hit: TextMetaHit? = null,
    hits: List<TextMetaHit>? = null, max: Int = 0): T =
    Json.decodeFromString(GoMetadata.call("text") {
        put("stage", stage)
        put("query", when (query) {
            is OnlineTextQuery -> Json.encodeToJsonElement(query.copy(durationSec = validTextDuration(query.durationSec)))
            is OnlineTextNeedQuery -> Json.encodeToJsonElement(query.copy(durationSec = validTextDuration(query.durationSec)))
            else -> Json.encodeToJsonElement(query)
        })
        hit?.let { put("hit", Json.encodeToJsonElement(it.copy(durationSec = validTextDuration(it.durationSec)))) }
        hits?.let { rows ->
            put("hits", Json.encodeToJsonElement(rows.map { it.copy(durationSec = validTextDuration(it.durationSec)) }))
            put("max", max)
        }
    })

fun isWeakTitle(title: String?, path: String?): Boolean = match("weak", OnlineTextNeedQuery(title, path = path))
fun titlesRelated(a: String?, b: String?): Boolean = match("related", OnlineTextNeedQuery(a), TextMetaHit(title = b, source = OnlineTextSource.WY))

/** OnlineTextQuery → OnlineTextNeedQuery（title 在 query 中非空保证） */
fun OnlineTextQuery.toNeedQuery(userEditedFields: List<String> = emptyList()): OnlineTextNeedQuery =
    OnlineTextNeedQuery(
        title = title,
        artist = artist,
        album = album,
        path = path,
        userEditedFields = userEditedFields,
        metaSources = metaSources,
        durationSec = durationSec,
    )

/**
 * artist/album 空，或 title 为弱标签时需要匹配；手改字段不参与缺口判定。
 * （util.ts needsOnlineTextMeta，含 child4 R4-2 cloud 来源再补约束）
 */
fun needsOnlineTextMeta(query: OnlineTextNeedQuery): Boolean = match("need", query)

fun buildKeyword(query: OnlineTextQuery): String =
    match("keyword", OnlineTextNeedQuery(query.title, query.artist, query.album))

fun hitFillsMissing(hit: TextMetaHit, query: OnlineTextNeedQuery): Boolean = match("fills", query, hit)

/**
 * 合并：弱 title + 相关 hit.title 可改 title；artist/album 仅补空。
 * 手改字段双保险：merge 前 strip（upsert 也会保护）。（util.ts mergeTextMetaFillEmpty）
 */
fun mergeTextMetaFillEmpty(latest: TextMetaMergeInput, hit: TextMetaHit): TextMetaMergeOutcome {
    val fields: Map<String, String> = match("merge", latest, hit)
    val next = latest.copy(title = fields["title"] ?: latest.title, artist = fields["artist"] ?: latest.artist,
        album = fields["album"] ?: latest.album)
    return TextMetaMergeOutcome(next, next != latest)
}

fun pickBestHit(hits: List<TextMetaHit>, query: OnlineTextQuery): TextMetaHit? =
    if (hits.isEmpty()) null else hits.getOrNull(match("pick", query, hits = hits))

fun rankTextHits(hits: List<TextMetaHit>, query: OnlineTextQuery, max: Int): List<TextMetaHit> {
    if (hits.isEmpty()) return emptyList()
    val indices: List<Int> = match("rank", query, hits = hits, max = max)
    return indices.map(hits::get)
}
