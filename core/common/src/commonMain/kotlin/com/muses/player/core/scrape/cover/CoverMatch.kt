package com.muses.player.core.scrape.cover
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import kotlinx.serialization.json.*

import com.muses.player.core.scrape.cover.provider.ItunesCoverProvider
import com.muses.player.core.scrape.cover.provider.KgCoverProvider
import com.muses.player.core.scrape.cover.provider.KwCoverProvider
import com.muses.player.core.scrape.cover.provider.MgCoverProvider
import com.muses.player.core.scrape.cover.provider.TxCoverProvider
import com.muses.player.core.scrape.cover.provider.WyCoverProvider
import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.scrape.text.NegativeCache

/**
 * 多源封面匹配编排（规格书 = src/features/cover/match.ts matchOnlineCoverRemote）：
 * 1. title 空白 → no-match 早退；
 * 2. songId 级负缓存命中（queryKey 一致且未过期）→ no-match 短路；
 * 3. 默认链 iTunes → kw → tx → wy → kg → mg（国内段对齐 any-listen sources）
 *    逐源尝试，首个 /^https?:\/\//i 命中即返回远程 URL（不落盘）；
 * 4. 全链无命中：写负缓存，sawNetworkError 区分 network / no-match。
 *
 * 负缓存 TTL 45min / 容量 256 与文本链相同常量但独立实例
 * （Web 为 match.ts 模块级独立 Map，此处新建 NegativeCache 实例对齐）。
 *
 * W2 上收注：`System.currentTimeMillis()` → [platformNowMs]（commonMain 等价替身，actual 即 System）。
 */
class CoverMatcher(
    providers: List<CoverProvider>,
    val negativeCache: NegativeCache = NegativeCache(),
) {

    /** 供 UI 单曲重试时清除限流未命中的负缓存。 */
    fun invalidateNegativeCache(songId: String) {
        negativeCache.remove(songId)
    }

    private val providers: List<CoverProvider> = providers

    suspend fun match(query: OnlineCoverQuery): OnlineCoverMatchResult {
        val title = query.title.trim()
        if (title.isEmpty()) {
            return OnlineCoverMatchResult.Fail(OnlineCoverMatchFailReason.NO_MATCH)
        }

        return negativeCache.search(query.songId, NegativeCache.key(query.title, query.artist, query.album), providers,
            { network -> OnlineCoverMatchResult.Fail(if (network) OnlineCoverMatchFailReason.NETWORK else OnlineCoverMatchFailReason.NO_MATCH) }
        ) { provider ->
            val url = provider.searchCoverUrl(query) ?: return@search null
            if (hostResult<Boolean>(HostApi.memoUrl(url = url)))
                OnlineCoverMatchResult.Ok(remoteUrl = url, source = provider.id) else null
        }
    }

    companion object {
        /** match.ts NEGATIVE_CACHE_TTL_MS = 45 * 60 * 1000 */
        const val NEGATIVE_CACHE_TTL_MS: Long = 45 * 60 * 1000L

        /** /^https?:\/\//i 命中校验 */

        fun defaultProviders(http: ScrapeHttp): List<CoverProvider> = listOf(
            ItunesCoverProvider(http),
            KwCoverProvider(http),
            TxCoverProvider(http),
            WyCoverProvider(http),
            KgCoverProvider(http),
            MgCoverProvider(http),
        )

        /** 默认装配：默认链 + 默认负缓存 */
        fun withDefaultProviders(http: ScrapeHttp = ScrapeHttp()): CoverMatcher =
            CoverMatcher(defaultProviders(http))
    }
}
