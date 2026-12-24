package com.muses.player.core.scrape.cover
import com.muses.player.core.model.scrape.*
import com.muses.player.core.scrape.text.match
import kotlinx.serialization.json.*
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult
import com.muses.player.core.scrape.text.NegativeCache

class CoverMatcher(
    private val providers: List<CoverProvider>,
    val negativeCache: NegativeCache = NegativeCache(),
) {

    /** 供 UI 单曲重试时清除限流未命中的负缓存。 */
    fun invalidateNegativeCache(songId: String) {
        negativeCache.remove(songId)
    }

    suspend fun match(query: OnlineCoverQuery): OnlineCoverMatchResult {
        val input = OnlineTextQuery(query.songId, query.title, artist = query.artist, album = query.album)
        val plan = match<JsonObject>("prepare", input, cover = true, cache = negativeCache)
        if ("failure" in plan) return OnlineCoverMatchResult.Fail(OnlineCoverMatchFailReason.NO_MATCH)
        return negativeCache.search(query.songId, plan.getValue("key").jsonPrimitive.content, providers,
            { network -> OnlineCoverMatchResult.Fail(if (network) OnlineCoverMatchFailReason.NETWORK else OnlineCoverMatchFailReason.NO_MATCH) }
        ) { provider ->
            val url = provider.searchCoverUrl(query) ?: return@search null
            if (hostResult<Boolean>(HostApi.memoUrl(url = url)))
                OnlineCoverMatchResult.Ok(remoteUrl = url, source = provider.id) else null
        }
    }
}
