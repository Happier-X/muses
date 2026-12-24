package com.muses.player.core.scrape.gdstudio

import com.muses.player.core.data.store.platformNowMs
import com.muses.player.core.model.scrape.OnlineTextQuery
import com.muses.player.core.model.scrape.OnlineTextSource
import com.muses.player.core.model.scrape.TextMetaHit
import com.muses.player.core.scrape.cover.CoverProvider
import com.muses.player.core.scrape.cover.OnlineCoverQuery
import com.muses.player.core.scrape.cover.OnlineCoverSource
import com.muses.player.core.scrape.editmeta.EditCloudMetaQuery
import com.muses.player.core.scrape.editmeta.LyricsHit
import com.muses.player.core.scrape.editmeta.LyricsSearchPort
import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.network.ProviderHttpException
import com.muses.player.core.scrape.text.TextMetaProvider
import com.muses.player.core.scrape.*
import com.muses.player.core.scrape.text.pickBestHit
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/** GD 音乐台（music.gdstudio.xyz）刮削接口，三个维度共用搜索结果及请求预算。 */
class GdScrapeClient(
    private val http: ScrapeHttp,
    private val enabled: suspend () -> Boolean = { true },
    private val now: () -> Long = { platformNowMs() },
) {
    private val budgetMutex = Mutex()
    private val requestTimes = ArrayDeque<Long>()
    private val catalog = SearchCatalog("gd", now) { url ->
        budgetMutex.withLock {
            val time = now()
            while (requestTimes.firstOrNull()?.let { it <= time - 300_000 } == true) requestTimes.removeFirst()
            if (requestTimes.size >= 50) throw ProviderHttpException(429)
            requestTimes.addLast(time)
        }
        http.getJson(url)
    }

    internal suspend fun search(title: String, artist: String?, album: String? = null) =
        if (enabled()) catalog.search(title, artist, album) else CatalogRows()

    internal suspend fun cover(url: String) = if (enabled()) catalog.cover(url) else null
    internal suspend fun lyrics(url: String) = if (enabled()) catalog.lyric(url) else null
}

class GdTextProvider(private val client: GdScrapeClient) : TextMetaProvider {
    override val id = OnlineTextSource.GD
    override suspend fun searchCandidates(query: OnlineTextQuery): List<TextMetaHit> =
        client.search(query.title, query.artist).hits
    override suspend fun search(query: OnlineTextQuery) = pickBestHit(searchCandidates(query), query)
}

class GdCoverProvider(private val client: GdScrapeClient) : CoverProvider {
    override val id = OnlineCoverSource.GD
    override suspend fun searchCoverUrl(query: OnlineCoverQuery): String? {
        if (query.artist.isNullOrBlank()) return null
        for (url in client.search(query.title, query.artist, query.album).covers) client.cover(url)?.let { return it }
        return null
    }
}

class GdLyricsPort(private val client: GdScrapeClient) : LyricsSearchPort {
    override val id = "gdstudio"
    override suspend fun searchLyrics(query: EditCloudMetaQuery): LyricsHit? {
        if (query.artist.isNullOrBlank()) return null
        for (url in client.search(query.title, query.artist, query.album).lyrics) client.lyrics(url)?.let { return it }
        return null
    }
}
