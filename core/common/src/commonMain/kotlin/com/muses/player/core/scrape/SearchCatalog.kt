package com.muses.player.core.scrape

import com.muses.player.core.model.scrape.TextMetaHit
import com.muses.player.core.network.*
import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.scrape.editmeta.LyricsHit
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.*

@Serializable
internal data class CatalogRows(
    val url: String? = null,
    val headers: Map<String, String> = emptyMap(),
    val hits: List<TextMetaHit> = emptyList(),
    val covers: List<String> = emptyList(),
    val lyrics: List<String> = emptyList(),
)

internal class SearchCatalog(
    private val source: String,
    private val now: () -> Long,
    private val http: ScrapeHttp,
    private val beforeRequest: suspend () -> Unit = {},
) {
    private val mutex = Mutex()
    private val session = java.util.UUID.randomUUID().toString()

    private suspend fun fetch(url: String, headers: Map<String, String> = emptyMap()): JsonElement {
        beforeRequest()
        return http.getJson(url, headers)
    }

    private inline fun <reified T> call(stage: String, doc: JsonElement? = null, title: String? = null,
        artist: String? = null, album: String? = null, diagnostic: Boolean = false): T = Json.decodeFromString(GoMetadata.call("catalog") {
        put("source", source)
        put("stage", stage)
        put("session", session)
        put("now", now())
        put("diagnosing", diagnostic)
        put("title", title)
        put("artist", artist)
        put("album", album)
        doc?.let { put("document", it) }
    })

    suspend fun search(title: String, artist: String?, album: String? = null): CatalogRows {
        val diagnostic = kotlin.coroutines.coroutineContext[ProviderDiagnosticContext.Key] != null
        return mutex.withLock {
            val plan = call<CatalogRows?>("lookup", null, title, artist, album, diagnostic)
                ?: error("搜索返回结构无效")
            val url = plan.url ?: return@withLock plan
            call<CatalogRows?>("search", fetch(url, plan.headers), title, artist, album, diagnostic)
                ?: error("搜索返回结构无效")
        }
    }

    suspend fun cover(url: String, headers: Map<String, String> = emptyMap()) =
        call<String?>("cover", fetch(url, headers).jsonObject)?.takeIf(String::isNotEmpty)
    suspend fun lyric(url: String) = call<LyricsHit?>("lyric", fetch(url).jsonObject)
}
