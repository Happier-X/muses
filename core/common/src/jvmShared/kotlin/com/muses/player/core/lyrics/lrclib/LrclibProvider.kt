package com.muses.player.core.lyrics.lrclib

import com.muses.player.core.lyrics.http.LyricsHttp
import com.muses.player.core.lyrics.provider.lookupLyrics
import com.muses.player.core.model.lyrics.*

suspend fun searchLrclibLyrics(http: LyricsHttp, query: OnlineLyricsQuery) = lookupLyrics(http, query, "lrclib")

class LrclibProvider(private val http: LyricsHttp) :
    com.muses.player.core.model.lyrics.LyricsProvider {

    override val id = com.muses.player.core.model.lyrics.OnlineLyricsSource.LRCLIB

    override suspend fun searchLyrics(query: OnlineLyricsQuery): OnlineLyricsProviderHit? =
        searchLrclibLyrics(http, query)
}
