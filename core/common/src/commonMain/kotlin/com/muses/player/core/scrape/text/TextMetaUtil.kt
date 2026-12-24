package com.muses.player.core.scrape.text

import com.muses.player.core.scrape.NativeApi

import com.muses.player.core.model.scrape.OnlineTextQuery
import com.muses.player.core.model.scrape.TextMetaHit
import kotlinx.serialization.json.*

private fun Double?.duration() = this?.takeIf { it.isFinite() && it > 0 }
private fun TextMetaHit.sanitized() = copy(durationSec = durationSec.duration())

internal inline fun <reified T> match(stage: String, query: OnlineTextQuery, hit: TextMetaHit? = null,
    hits: List<TextMetaHit>? = null, max: Int = 0, cover: Boolean = false, cache: NegativeCache? = null): T =
    Json.decodeFromString(textRequest(stage, query, hit, hits, max, cover, cache))

internal fun textRequest(stage: String, query: OnlineTextQuery, hit: TextMetaHit?,
    hits: List<TextMetaHit>?, max: Int, cover: Boolean, cache: NegativeCache?) =
    NativeApi.textMatch(stage = stage, query = query.copy(durationSec = query.durationSec.duration()),
        id = cache?.let { query.songId }, scope = cache?.scope, now = cache?.now?.invoke(), cover = cover,
        hit = hit?.sanitized(), hits = hits?.map { it.sanitized() }, max = max).toString()

fun pickBestHit(hits: List<TextMetaHit>, query: OnlineTextQuery): TextMetaHit? =
    hits.getOrNull(match("pick", query, hits = hits))

fun rankTextHits(hits: List<TextMetaHit>, query: OnlineTextQuery, max: Int): List<TextMetaHit> =
    match<List<Int>>("rank", query, hits = hits, max = max).map(hits::get)
