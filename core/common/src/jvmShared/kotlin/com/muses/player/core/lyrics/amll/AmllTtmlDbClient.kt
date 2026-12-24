package com.muses.player.core.lyrics.amll

import com.muses.player.core.lyrics.http.LyricsHttp
import com.muses.player.core.model.lyrics.*
import com.muses.player.core.model.scrape.MatchConfidence
import com.muses.player.core.network.ProviderDiagnosticContext
import com.muses.player.core.scrape.GoMetadata
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.*

@Serializable
private data class Reply(
    val index: Boolean = false, val reason: String? = null,
    val file: String = "", val score: Int = 0, val url: String = "", val ttml: String = "",
)

open class AmllTtmlDbClient(
    private val http: LyricsHttp,
    private val indexRepository: AmllIndexRepository,
    private val nowMs: () -> Long = System::currentTimeMillis,
) {
    private val session = UUID.randomUUID().toString()
    private val loading = Mutex()

    open suspend fun match(query: AmllMatchQuery): AmllMatchResult {
        val diagnosing = kotlin.coroutines.coroutineContext[ProviderDiagnosticContext.Key] != null
        fun invoke(stage: String, block: JsonObjectBuilder.() -> Unit = {}) =
            Json.decodeFromString<Reply>(GoMetadata.call("amll") {
                put("session", session)
                put("stage", stage)
                put("songId", query.songId)
                put("title", query.title)
                put("artist", query.artist)
                put("album", query.album)
                put("duration", query.durationSec?.takeIf { it.isFinite() && it > 0 })
                put("now", nowMs())
                put("diagnosing", diagnosing)
                put("bypass", query.bypassNegativeCache)
                block()
            })
        val reply = try {
            var plan = invoke("match")
            if (plan.index) loading.withLock {
                if (invoke("match").index) {
                    // 分批传送大索引，每批都在完整的 JSON 行之间切分。
                    val text = indexRepository.loadFromNetwork()
                    var start = 0
                    do {
                        val end = text.indexOf('\n', start + 128 * 1024).let { if (it < 0) text.length else it + 1 }
                        invoke("index") {
                            put("raw", text.substring(start, end))
                            put("reset", start == 0)
                            put("last", end == text.length)
                        }
                        start = end
                    } while (start < text.length)
                }
                plan = invoke("match")
            }
            if (plan.url.isEmpty()) plan else {
                val text = http.getText(plan.url, emptyMap(), 12L)
                invoke("fetched") {
                    put("raw", text)
                    put("score", plan.score)
                    put("value", plan.file)
                }
            }
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            invoke("failed")
        }
        reply.reason?.let { return AmllMatchResult.Fail(AmllFailReason.valueOf(it)) }
        if (reply.ttml.isEmpty()) return AmllMatchResult.Fail(AmllFailReason.PARSE)
        return AmllMatchResult.Ok(reply.ttml, reply.file, reply.score, MatchConfidence.HIGH)
    }
}
