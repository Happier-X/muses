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

    internal suspend fun search(query: OnlineTextQuery) = catalog.search(query.title, query.artist).hits

    internal suspend fun cover(query: OnlineCoverQuery): String? {
        if (query.artist.isNullOrBlank()) return null
        val rows = catalog.search(query.title, query.artist, query.album)
        for (url in rows.covers) {
            optionalResult { catalog.cover(url, rows.headers) }?.let { return it }
        }
        return null
    }
}

class MusicBrainzTextProvider(private val client: MusicBrainzClient) : TextMetaProvider {
    override val id = OnlineTextSource.MUSICBRAINZ
    override suspend fun search(query: OnlineTextQuery) = pickBestHit(searchCandidates(query), query)
    override suspend fun searchCandidates(query: OnlineTextQuery) = client.search(query)
}
class MusicBrainzCoverProvider(private val client: MusicBrainzClient) : CoverProvider {
    override val id = OnlineCoverSource.MUSICBRAINZ
    override suspend fun searchCoverUrl(query: OnlineCoverQuery) = client.cover(query)
}

private suspend fun <T> optionalResult(fetch: suspend () -> T): T? =
    try { expectingProviderNotFound { fetch() } }
    catch (e: ProviderHttpException) { if (e.status == 404) null else throw e }

class LrcApiLyricsPort(private val http: ScrapeHttp, private val baseUrl: suspend () -> String = { DEFAULT_LRC_API_URL }) : LyricsSearchPort {
    override val id = "lrcapi"
    override suspend fun searchLyrics(query: EditCloudMetaQuery): LyricsHit? = with(query) {
        val url = HostApi.Search.lrcUrl(base = baseUrl(), cover = false, title = title, artist = artist, album = album) ?: return null
        val text = optionalResult { http.getText(url) } ?: return null
        HostApi.Search.lrcHit(text)
    }
}

class LrcApiCoverProvider(private val http: ScrapeHttp, private val baseUrl: suspend () -> String = { DEFAULT_LRC_API_URL }) : CoverProvider {
    override val id = OnlineCoverSource.LRCAPI
    override suspend fun searchCoverUrl(query: OnlineCoverQuery): String? = with(query) {
        val url = HostApi.Search.lrcUrl(base = baseUrl(), cover = true, title = title, artist = artist, album = album) ?: return null
        optionalResult { http.verifyImage(url); url }
    }
}
