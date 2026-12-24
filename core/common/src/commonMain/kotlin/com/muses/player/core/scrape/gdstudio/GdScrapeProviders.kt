package com.muses.player.core.scrape.gdstudio
import com.muses.player.core.data.store.platformNowMs
import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.network.ProviderHttpException
import com.muses.player.core.scrape.*
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/** GD 音乐台（music.gdstudio.xyz）刮削接口，三个维度共用搜索结果及请求预算。 */
class GdScrapeClient(
    private val http: ScrapeHttp,
    private val enabled: suspend () -> Boolean = { true },
    private val now: () -> Long = { platformNowMs() },
) {
    private val budgetMutex = Mutex()
    private var requestTimes = emptyList<Long>()
    private val catalog = SearchCatalog("gd", now, http) {
        budgetMutex.withLock {
            requestTimes = HostApi.Search.catalogBudget(times = payload(requestTimes), now = now())
                ?: throw ProviderHttpException(429)
        }
    }

    internal suspend fun search(title: String, artist: String?, album: String? = null) =
        if (enabled()) catalog.search(title, artist, album) else CatalogRows()

    internal suspend fun cover(url: String) = if (enabled()) catalog.cover(url) else null
    internal suspend fun lyrics(url: String) = if (enabled()) catalog.lyric(url) else null
}
