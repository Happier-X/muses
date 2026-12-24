package com.muses.player.core.scrape

import com.muses.player.core.model.scrape.TextMetaHit
import com.muses.player.core.network.*
import com.muses.player.core.scrape.editmeta.LyricsHit
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.*

@Serializable
internal data class CatalogRows(
    val hits: List<TextMetaHit> = emptyList(),
    val covers: List<String> = emptyList(),
    val lyrics: List<String> = emptyList(),
)

internal class SearchCatalog(
    private val source: String,
    private val now: () -> Long,
    private val fetch: suspend (String) -> JsonElement,
) {
    private val mutex = Mutex()
    private val cache = linkedMapOf<String, Pair<Long, JsonElement>>()

    private inline fun <reified T> call(stage: String, doc: JsonElement? = null, title: String? = null,
        artist: String? = null, album: String? = null): T = Json.decodeFromString(GoMetadata.call("catalog") {
        put("source", source)
        put("stage", stage)
        put("title", title)
        put("artist", artist)
        put("album", album)
        doc?.let { put("document", it) }
    })

    suspend fun search(title: String, artist: String?, album: String? = null): CatalogRows {
        if (title.isBlank()) return CatalogRows()
        val url = call<String>("url", title = title, artist = artist)
        val bypass = source == "mb" && kotlin.coroutines.coroutineContext[ProviderDiagnosticContext.Key] != null
        return mutex.withLock {
            val cached = cache[url]?.takeIf { !bypass && now() - it.first < 300_000 }
            val doc = cached?.second ?: fetch(url)
            val rows = call<CatalogRows?>("search", doc, title, artist, album) ?: error("搜索返回结构无效")
            if (!bypass && cached == null) {
                if (cache.size >= 32) cache.remove(cache.keys.first())
                cache[url] = now() to doc
            }
            rows
        }
    }

    suspend fun cover(url: String) = call<String?>("cover", fetch(url).jsonObject)?.takeIf(String::isNotEmpty)
    suspend fun lyric(url: String) = call<LyricsHit?>("lyric", fetch(url).jsonObject)
}
