package com.muses.player.core.scrape.text

import com.muses.player.core.model.scrape.*
import kotlinx.serialization.json.*

class TextMetaMatcher(
    private val providers: List<TextMetaProvider>,
    val negativeCache: NegativeCache = NegativeCache(),
) {

    /** 供 UI 单曲重试时清除限流未命中的负缓存（NETWORK 不入缓存，但 NO_MATCH 需要可重试）。 */
    fun invalidateNegativeCache(songId: String) {
        negativeCache.remove(songId)
    }

    suspend fun match(query: OnlineTextQuery): OnlineTextMatchResult {
        val plan = match<JsonObject>("prepare", query, cache = negativeCache)
        plan["failure"]?.let { return OnlineTextMatchResult.Fail(OnlineTextMatchFailReason.valueOf(it.jsonPrimitive.content)) }
        return negativeCache.search(query.songId, plan.getValue("key").jsonPrimitive.content, providers,
            { network -> OnlineTextMatchResult.Fail(if (network) OnlineTextMatchFailReason.NETWORK else OnlineTextMatchFailReason.NO_MATCH) }
        ) { provider ->
            val hit = provider.search(query) ?: return@search null
            val confidence = match<MatchConfidence?>("accept", query, hit) ?: return@search null
            OnlineTextMatchResult.Ok(hit.copy(source = provider.id), confidence)
        }
    }
}
