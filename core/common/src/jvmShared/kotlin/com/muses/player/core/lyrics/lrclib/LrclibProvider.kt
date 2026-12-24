package com.muses.player.core.lyrics.lrclib

import com.muses.player.core.lyrics.http.LyricsHttp
import com.muses.player.core.lyrics.provider.lookupLyrics
import com.muses.player.core.model.lyrics.*

class LrclibProvider(private val http: LyricsHttp) :
    com.muses.player.core.model.lyrics.LyricsProvider {

    override val id = com.muses.player.core.model.lyrics.OnlineLyricsSource.LRCLIB

    override suspend fun searchLyrics(query: OnlineLyricsQuery): OnlineLyricsProviderHit? =
        lookupLyrics(http, query, id.wire)
}
