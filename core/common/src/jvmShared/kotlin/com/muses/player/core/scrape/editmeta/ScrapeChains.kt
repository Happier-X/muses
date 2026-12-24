package com.muses.player.core.scrape.editmeta

import com.muses.player.core.lyrics.amll.AmllTtmlDbClient
import com.muses.player.core.lyrics.http.LyricsHttp
import com.muses.player.core.lyrics.lrclib.LrclibProvider
import com.muses.player.core.lyrics.provider.PlatformLyricsProvider
import com.muses.player.core.model.scrape.OnlineTextSource
import com.muses.player.core.scrape.*
import com.muses.player.core.scrape.cover.*
import com.muses.player.core.scrape.gdstudio.*
import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.scrape.international.*
import com.muses.player.core.scrape.text.TextMetaMatcher
import kotlinx.serialization.json.put

class ScrapeChains(
    http: ScrapeHttp, lyrics: LyricsHttp, amll: AmllTtmlDbClient, lrc: LrclibProvider,
    gd: GdScrapeClient, mb: MusicBrainzClient, settings: LrcApiSettingsStore, desktop: Boolean,
) {
    private val order = workflow<Map<String, List<String>>>("chains") { put("desktop", desktop) }
    private val text = order.getValue("text").map {
        when (it) {
            "GD" -> GdTextProvider(gd)
            "MUSICBRAINZ" -> MusicBrainzTextProvider(mb)
            else -> GoTextProvider(http, OnlineTextSource.valueOf(it))
        }
    }
    private val covers = order.getValue("cover").map {
        when (it) {
            "GD" -> GdCoverProvider(gd)
            "MUSICBRAINZ" -> MusicBrainzCoverProvider(mb)
            "LRCAPI" -> LrcApiCoverProvider(http, settings::readBaseUrl)
            else -> GoCoverProvider(http, OnlineCoverSource.valueOf(it))
        }
    }
    val textMatcher = TextMetaMatcher(text)
    val coverMatcher = CoverMatcher(covers)
    val search = EditCloudMetaSearch(text, covers, buildList {
        add(AmllLyricsPort(amll))
        PlatformLyricsProvider.defaultChain(lyrics).forEach { add(ProviderLyricsPort(it)) }
        add(ProviderLyricsPort(lrc))
        add(GdLyricsPort(gd))
        add(LrcApiLyricsPort(http, settings::readBaseUrl))
    }, http::verifyImage)
}
