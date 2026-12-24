package com.muses.player.core.scrape.text

import com.muses.player.core.model.scrape.OnlineTextQuery
import com.muses.player.core.model.scrape.TextMetaHit
import com.muses.player.core.scrape.GoMetadata
import kotlinx.serialization.json.*

private fun Double?.duration() = this?.takeIf { it.isFinite() && it > 0 }
private fun TextMetaHit.sanitized() = copy(durationSec = durationSec.duration())

internal inline fun <reified T> match(stage: String, query: OnlineTextQuery, hit: TextMetaHit? = null,
    hits: List<TextMetaHit>? = null, max: Int = 0, cover: Boolean = false, cache: NegativeCache? = null): T =
    Json.decodeFromString(textRequest(stage, query, hit, hits, max, cover, cache))

internal fun textRequest(stage: String, query: OnlineTextQuery, hit: TextMetaHit?,
    hits: List<TextMetaHit>?, max: Int, cover: Boolean, cache: NegativeCache?) = GoMetadata.call("text") {
    put("stage", stage)
    put("query", Json.encodeToJsonElement(query.copy(durationSec = query.durationSec.duration())))
    cache?.let {
        put("id", query.songId)
        put("scope", it.scope)
        put("now", it.now())
    }
    if (cover) put("cover", true)
    hit?.let { put("hit", Json.encodeToJsonElement(it.sanitized())) }
    hits?.let { rows ->
        put("hits", Json.encodeToJsonElement(rows.map { it.sanitized() }))
        put("max", max)
    }
}

fun pickBestHit(hits: List<TextMetaHit>, query: OnlineTextQuery): TextMetaHit? =
    hits.getOrNull(match("pick", query, hits = hits))

fun rankTextHits(hits: List<TextMetaHit>, query: OnlineTextQuery, max: Int): List<TextMetaHit> =
    match<List<Int>>("rank", query, hits = hits, max = max).map(hits::get)
