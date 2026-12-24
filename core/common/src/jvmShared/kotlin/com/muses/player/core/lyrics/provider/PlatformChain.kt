package com.muses.player.core.lyrics.provider
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import com.muses.player.core.lyrics.http.LyricsHttp
import com.muses.player.core.model.lyrics.LyricsProvider
import com.muses.player.core.model.lyrics.OnlineLyricsProviderHit
import com.muses.player.core.model.lyrics.OnlineLyricsQuery
import com.muses.player.core.model.lyrics.OnlineLyricsSource

/**
 * 平台歌词默认链（规格书 = src/features/lyrics/providers/platform.ts）：
 * kw → tx → wy → kg → mg；注册到 matchOnlineLyrics fallback（LRCLIB 之前由调用方组合）。
 *
 * 各 provider 与 Web 一致：失败返回 null 由链上下一源承接，异常向上抛由编排层归 network。
 */
class PlatformLyricsProvider(
    override val id: OnlineLyricsSource,
    private val http: LyricsHttp,
) : LyricsProvider {

    override suspend fun searchLyrics(query: OnlineLyricsQuery): OnlineLyricsProviderHit? =
        lookupLyrics(http, query, id.wire)

    companion object {
        /** platform.ts platformLyricsProviders 默认顺序 */
        fun defaultChain(http: LyricsHttp): List<PlatformLyricsProvider> =
            hostResult<List<OnlineLyricsSource>>(HostApi.lyricPlanOrder())
                .map { PlatformLyricsProvider(it, http) }
    }
}
