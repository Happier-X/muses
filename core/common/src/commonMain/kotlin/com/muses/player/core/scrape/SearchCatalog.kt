package com.muses.player.core.scrape

import com.muses.player.core.network.*
import com.muses.player.core.scrape.http.ScrapeHttp
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.*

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

    suspend fun search(title: String, artist: String?, album: String? = null): CatalogRows {
        val diagnostic = kotlin.coroutines.coroutineContext[ProviderDiagnosticContext.Key] != null
        return mutex.withLock {
            val plan = NativeApi.catalog(source = source, stage = "lookup", session = session, now = now(), diagnosing = diagnostic, title = title, artist = artist, album = album, document = null)
                ?: HostNotice.SearchMalformed.fail()
            val url = plan.url ?: return@withLock plan
            fetch(url, plan.headers).let { NativeApi.catalog(source = source, stage = "search", session = session, now = now(), diagnosing = diagnostic, title = title, artist = artist, album = album, document = it) }
                ?: HostNotice.SearchMalformed.fail()
        }
    }

    suspend fun cover(url: String, headers: Map<String, String> = emptyMap()) =
        fetch(url, headers).let { NativeApi.catalogCover(source = source, stage = "cover", session = session, now = now(), document = it.jsonObject) }?.takeIf(String::isNotEmpty)
    suspend fun lyric(url: String) = fetch(url).let { NativeApi.catalogLyric(source = source, stage = "lyric", session = session, now = now(), document = it.jsonObject) }
}
