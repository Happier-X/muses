package com.muses.player.core.scrape.international

import com.muses.player.core.data.store.platformNowMs
import com.muses.player.core.model.scrape.*
import com.muses.player.core.network.ProviderHttpException
import com.muses.player.core.network.expectingProviderNotFound
import com.muses.player.core.scrape.cover.*
import com.muses.player.core.scrape.editmeta.*
import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.scrape.text.*
import com.muses.player.core.scrape.*

class MusicBrainzClient(private val http: ScrapeHttp, private val now: () -> Long = { platformNowMs() }) {
    private val catalog = SearchCatalog("mb", now, http)

    internal suspend fun search(query: OnlineTextQuery) = search(query.title, query.artist).hits
    internal suspend fun search(title: String, artist: String?, album: String? = null) = catalog.search(title, artist, album)
    internal suspend fun cover(url: String, headers: Map<String, String>) = catalog.cover(url, headers)
}

internal suspend fun <T> optionalResult(fetch: suspend () -> T): T? =
    try { expectingProviderNotFound { fetch() } }
    catch (e: ProviderHttpException) { if (e.status == 404) null else throw e }
