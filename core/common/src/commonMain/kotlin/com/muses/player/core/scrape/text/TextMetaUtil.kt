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

@Serializable
data class OnlineTextNeedQuery(
    val title: String?,
    val artist: String? = null,
    val album: String? = null,
    val path: String? = null,
    /** 可选：用户手改保护；全保护时早退 */
    val userEditedFields: List<String> = emptyList(),
    /**
     * 可选：现字段来源标记（child4 R4-2）。
     * 当被补字段来源已是 cloud（上次低质量补缺）时，要求齐备 duration+artist 才再补，
     * 避免低质量循环重写。
     */
    val metaSources: MetaSources? = null,
    /** 查询时长（秒）；可选，参与 cloud 来源字段的再补约束（child4 R4-2） */
    val durationSec: Double? = null,
)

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

@Serializable
data class TextMetaMergeInput(
    val title: String,
    val path: String? = null,
    val artist: String? = null,
    val album: String? = null,
    val userEditedFields: List<String> = emptyList(),
)

/**
 * 合并结果：next 为合并后的新值；changed 标记是否有实际变化。
 * （util.ts mergeTextMetaFillEmpty 返回 { next, changed }）
 */
data class TextMetaMergeOutcome(val next: TextMetaMergeInput, val changed: Boolean)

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
