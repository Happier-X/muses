package com.muses.player.core.scrape.text

import com.muses.player.core.model.scrape.OnlineTextMatchFailReason
import com.muses.player.core.model.scrape.OnlineTextMatchResult
import com.muses.player.core.model.scrape.OnlineTextQuery
import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.scrape.text.provider.KgProvider
import com.muses.player.core.scrape.text.provider.KwProvider
import com.muses.player.core.scrape.text.provider.MgProvider
import com.muses.player.core.scrape.text.provider.TxProvider
import com.muses.player.core.scrape.text.provider.WyProvider

/**
 * 五源文本元数据匹配编排（规格书 = src/features/metadata/match.ts matchOnlineTextMeta）：
 * 1. title 空白 → no-match；
 * 2. needsOnlineTextMeta=false → not-needed 早退；
 * 3. 负缓存命中（queryKey 一致且未过期）→ no-match 短路；
 * 4. 按链序逐源搜索，命中且 hitFillsMissing 即返回（confidence 由 classifyTextMetaConfidence 判定）；
 * 5. 全链无命中：写负缓存，返回 network（链中出现过异常）或 no-match。
 *
 * W2 上收注：`System.currentTimeMillis()` → [platformNowMs]（commonMain 等价替身，actual 即 System）。
 */
class TextMetaMatcher(
    private val providers: List<TextMetaProvider>,
    val negativeCache: NegativeCache = NegativeCache(),
) {

    /** 供 UI 单曲重试时清除限流未命中的负缓存（NETWORK 不入缓存，但 NO_MATCH 需要可重试）。 */
    fun invalidateNegativeCache(songId: String) {
        negativeCache.remove(songId)
    }

    suspend fun match(query: OnlineTextQuery): OnlineTextMatchResult {
        val title = query.title.trim()
        if (title.isEmpty()) {
            return OnlineTextMatchResult.Fail(OnlineTextMatchFailReason.NO_MATCH)
        }

        if (!needsOnlineTextMeta(query.toNeedQuery())) {
            return OnlineTextMatchResult.Fail(OnlineTextMatchFailReason.NOT_NEEDED)
        }

        return negativeCache.search(query.songId, NegativeCache.buildQueryKey(query), providers,
            { network -> OnlineTextMatchResult.Fail(if (network) OnlineTextMatchFailReason.NETWORK else OnlineTextMatchFailReason.NO_MATCH) }
        ) { provider ->
            val hit = provider.search(query)?.takeIf { hitFillsMissing(it, query.toNeedQuery()) }
                ?.copy(source = provider.id) ?: return@search null
            OnlineTextMatchResult.Ok(hit, classifyTextMetaConfidence(hit, query))
        }
    }

    companion object {
        /** match.ts NEGATIVE_CACHE_TTL_MS */
        const val NEGATIVE_CACHE_TTL_MS: Long = 45 * 60 * 1000L

        /**
         * 默认链：kw → tx → wy → kg → mg（对齐 any-listen 国内段，match.ts defaultProviders）
         */
        fun defaultProviders(http: ScrapeHttp): List<TextMetaProvider> = listOf(
            KwProvider(http),
            TxProvider(http),
            WyProvider(http),
            KgProvider(http),
            MgProvider(http),
            com.muses.player.core.scrape.international.ItunesTextProvider(http),
            com.muses.player.core.scrape.international.MusicBrainzTextProvider(com.muses.player.core.scrape.international.MusicBrainzClient(http)),
        )

        /** 默认装配：默认链 + 默认负缓存 */
        fun withDefaultProviders(http: ScrapeHttp = ScrapeHttp()): TextMetaMatcher =
            TextMetaMatcher(defaultProviders(http))
    }
}
