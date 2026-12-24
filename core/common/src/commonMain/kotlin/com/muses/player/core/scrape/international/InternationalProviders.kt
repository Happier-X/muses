package com.muses.player.core.scrape.international

import com.muses.player.core.data.store.platformNowMs
import com.muses.player.core.model.scrape.*
import com.muses.player.core.network.ProviderHttpException
import com.muses.player.core.network.expectingProviderNotFound
import com.muses.player.core.scrape.cover.*
import com.muses.player.core.scrape.editmeta.*
import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.scrape.text.*
import com.muses.player.core.scrape.text.provider.urlEncode
import com.muses.player.core.scrape.SearchCatalog

/** Apple 官方歌曲搜索；审核保留多个发行版本，补缺链仍按现有规则选取。 */
class ItunesTextProvider(http: ScrapeHttp) : com.muses.player.core.scrape.GoTextProvider(http, OnlineTextSource.ITUNES)

class MusicBrainzClient(private val http: ScrapeHttp, private val now: () -> Long = { platformNowMs() }) {
    private val headers = mapOf("User-Agent" to "Muses/0.9 (https://github.com/Happier-X/muses)", "Accept" to "application/json")
    private val catalog = SearchCatalog("mb", now) { http.getJson(it, headers) }

    internal suspend fun search(query: OnlineTextQuery) = catalog.search(query.title, query.artist).hits.distinct()

    internal suspend fun cover(query: OnlineCoverQuery): String? {
        if (query.artist.isNullOrBlank()) return null
        for (url in catalog.search(query.title, query.artist, query.album).covers) {
            try {
                expectingProviderNotFound { catalog.cover(url) }?.let { return it }
            } catch (e: ProviderHttpException) {
                if (e.status != 404) throw e
            }
        }
        return null
    }
}

class MusicBrainzTextProvider(private val client: MusicBrainzClient) : TextMetaProvider {
    override val id = OnlineTextSource.MUSICBRAINZ
    override suspend fun search(query: OnlineTextQuery) = pickBestHit(searchCandidates(query), query)
    override suspend fun searchCandidates(query: OnlineTextQuery) = client.search(query)
}
class MusicBrainzCoverProvider(private val client: MusicBrainzClient) : CoverProvider {
    override val id = OnlineCoverSource.MUSICBRAINZ
    override suspend fun searchCoverUrl(query: OnlineCoverQuery) = client.cover(query)
}

/** 仅传入搜索词，不向公开服务发送本地文件路径。 */
internal fun lrcApiUrl(base: String, endpoint: String, title: String, artist: String?, album: String?): String =
    "${base.trimEnd('/')}/$endpoint?title=${urlEncode(title.trim())}" +
        "&artist=${urlEncode(artist.orEmpty().trim())}&album=${urlEncode(album.orEmpty().trim())}"

class LrcApiLyricsPort(private val http: ScrapeHttp, private val baseUrl: suspend () -> String = { DEFAULT_LRC_API_URL }) : LyricsSearchPort {
    override val id = "lrcapi"
    override suspend fun searchLyrics(query: EditCloudMetaQuery): LyricsHit? {
        if (query.title.isBlank()) return null
        val text = try { expectingProviderNotFound { http.getText(lrcApiUrl(baseUrl(), "lyrics", query.title, query.artist, query.album)).trim() } }
        catch (e: ProviderHttpException) { if (e.status == 404) return null else throw e }
        if (text.isBlank() || text.equals("Lyrics not found.", true)) return null
        // 接口出错时可能返回 HTML；不把网页或 JSON 错误内容当歌词保存。
        if (!Regex("\\[\\d{1,3}:\\d{2}(?:[.:]\\d+)?]").containsMatchIn(text)) return null
        return LyricsHit(text, "lrc")
    }
}
class LrcApiCoverProvider(private val http: ScrapeHttp, private val baseUrl: suspend () -> String = { DEFAULT_LRC_API_URL }) : CoverProvider {
    override val id = OnlineCoverSource.LRCAPI
    override suspend fun searchCoverUrl(query: OnlineCoverQuery): String? {
        if (query.title.isBlank() || query.artist.isNullOrBlank()) return null
        val url = lrcApiUrl(baseUrl(), "cover", query.title, query.artist, query.album)
        try { expectingProviderNotFound { http.verifyImage(url) } }
        catch (e: ProviderHttpException) { if (e.status == 404) return null else throw e }
        return url
    }
}
