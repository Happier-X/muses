package com.muses.player.core.scrape

import com.muses.player.core.model.scrape.*
import com.muses.player.core.network.observeProviderRequest
import com.muses.player.core.scrape.cover.*
import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.scrape.text.*
import kotlinx.serialization.json.*

private suspend fun ScrapeHttp.searchSource(
    source: String, title: String?, artist: String?, album: String?, cover: Boolean, candidates: Boolean,
): ScrapeResponse {
    val plan = NativeApi.scrapePlan(source = source, title = title, artist = artist, album = album, cover = cover, candidates = candidates) ?: return ScrapeResponse()
    val raw = getText(plan.url, plan.headers)
    val result = observeProviderRequest(plan.url) {
        NativeApi.scrapeParse(source = source, title = title, artist = artist, album = album, cover = cover, candidates = candidates, raw = raw) ?: HostNotice.SearchMalformed.fail()
    }
    for (url in result.details) {
        hostAttempt({
            val headers = plan.headers + plan.detailHeaders
            val pic = NativeApi.scrapeDetail(source = source, title = title, artist = artist, album = album, cover = cover, candidates = candidates, raw = getText(url, headers))
            if (pic.isNotEmpty()) return ScrapeResponse(cover = pic)
        }) { e ->
            if (!plan.skipDetailErrors) throw e
        }
    }
    return result
}

class GoTextProvider(private val http: ScrapeHttp, override val id: OnlineTextSource) : TextMetaProvider {
    private suspend fun hits(q: OnlineTextQuery, candidates: Boolean) =
        http.searchSource(id.wire, q.title, q.artist, q.album, false, candidates).hits

    override suspend fun search(query: OnlineTextQuery) = pickBestHit(hits(query, false), query)
    override suspend fun searchCandidates(query: OnlineTextQuery) = hits(query, true)
}

class GoCoverProvider(private val http: ScrapeHttp, override val id: OnlineCoverSource) : CoverProvider {
    override suspend fun searchCoverUrl(query: OnlineCoverQuery) =
        http.searchSource(id.wire, query.title, query.artist, query.album, true, false).cover
}

val workflowJson = Json { encodeDefaults = true; ignoreUnknownKeys = true }

inline fun <reified T> payload(value: T) = workflowJson.encodeToJsonElement(value)
inline fun <reified T> hostResult(raw: String): T = workflowJson.decodeFromString(raw)

/** 宿主调用失败时使用业务回退，始终向上传播协程取消。 */
inline fun <T> hostAttempt(call: () -> T, recover: (Exception) -> T): T = try {
    call()
} catch (cancel: kotlinx.coroutines.CancellationException) {
    throw cancel
} catch (failure: Exception) {
    recover(failure)
}

inline fun <T> hostOptional(call: () -> T): T? = hostAttempt(call) { null }
