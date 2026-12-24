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

class ScrapeChains(
    http: ScrapeHttp, lyrics: LyricsHttp, amll: AmllTtmlDbClient, lrc: LrclibProvider,
    gd: GdScrapeClient, mb: MusicBrainzClient, settings: LrcApiSettingsStore, profile: ScrapeProfile,
) {
    private val text = profile.text.map {
        when (it) {
            "GD" -> GdTextProvider(gd)
            "MUSICBRAINZ" -> MusicBrainzTextProvider(mb)
            else -> GoTextProvider(http, OnlineTextSource.valueOf(it))
        }
    }
    private val covers = profile.cover.map {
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
        for (source in profile.lyrics) when (source) {
            "AMLL" -> add(AmllLyricsPort(amll))
            "PLATFORMS" -> PlatformLyricsProvider.defaultChain(lyrics).forEach { add(ProviderLyricsPort(it)) }
            "LRCLIB" -> add(ProviderLyricsPort(lrc))
            "GD" -> add(GdLyricsPort(gd))
            "LRCAPI" -> add(LrcApiLyricsPort(http, settings::readBaseUrl))
            else -> error("不支持的歌词源 $source")
        }
    }, http::verifyImage)
}
