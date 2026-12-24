package com.muses.player.core.scrape

import com.muses.player.core.model.scrape.*
import com.muses.player.core.network.observeProviderRequest
import com.muses.player.core.scrape.cover.*
import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.scrape.text.*
import kotlinx.coroutines.CancellationException
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.*

object GoMetadata {
    lateinit var request: (ByteArray) -> ByteArray

    fun call(action: String, body: JsonObjectBuilder.() -> Unit): String {
        val input = buildJsonObject { put("op", "metadata"); put("action", action); body() }
        val bytes = input.toString().encodeToByteArray()
        require(bytes.size <= 16 * 1024 * 1024) { "歌曲数据过大，请减少批量处理数量" }
        return request(bytes).decodeToString()
    }
}

@Serializable
private data class Plan(
    val url: String, val headers: Map<String, String>,
    val detailHeaders: Map<String, String> = emptyMap(), val skipDetailErrors: Boolean = false,
)

@Serializable
private data class Result(
    val hits: List<TextMetaHit> = emptyList(),
    val cover: String? = null,
    val details: List<String> = emptyList(),
)

private suspend fun ScrapeHttp.searchSource(
    source: String, title: String?, artist: String?, album: String?, cover: Boolean, candidates: Boolean,
): Result {
    fun run(action: String, raw: String? = null) = GoMetadata.call(action) {
        put("source", source)
        put("title", title)
        put("artist", artist)
        put("album", album)
        put("cover", cover)
        put("candidates", candidates)
        raw?.let { put("raw", it) }
    }
    val plan = Json.decodeFromString<Plan?>(run("plan")) ?: return Result()
    val raw = getText(plan.url, plan.headers)
    val result = observeProviderRequest(plan.url) {
        Json.decodeFromString<Result?>(run("parse", raw)) ?: error("搜索返回结构无效")
    }
    for (url in result.details) {
        try {
            val headers = plan.headers + plan.detailHeaders
            val pic = Json.decodeFromString<String>(run("detail", getText(url, headers)))
            if (pic.isNotEmpty()) return Result(cover = pic)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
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
internal fun bindHost(binding: String, arguments: List<JsonElement>, extra: (JsonObjectBuilder.() -> Unit)? = null): String {
    val raw = GoMetadata.call("workflow") {
        put("stage", "binding")
        put("binding", binding)
        put("arguments", JsonArray(arguments))
        if (extra != null) put("extra", buildJsonObject(extra))
    }
    check(raw != "\"__incompatible_binding__\"") { "客户端与宿主接口版本不一致" }
    return raw
}

inline fun <reified T> hostResult(raw: String): T = workflowJson.decodeFromString(raw)
