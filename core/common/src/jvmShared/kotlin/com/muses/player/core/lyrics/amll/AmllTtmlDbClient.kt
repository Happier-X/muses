package com.muses.player.core.lyrics.amll

import com.muses.player.core.scrape.hostAttempt

import com.muses.player.core.scrape.NativeApi

import com.muses.player.core.lyrics.http.LyricsHttp
import com.muses.player.core.model.lyrics.*
import com.muses.player.core.model.scrape.MatchConfidence
import com.muses.player.core.network.ProviderDiagnosticContext
import java.util.UUID
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.*

open class AmllTtmlDbClient(
    private val http: LyricsHttp,
    private val indexRepository: AmllIndexRepository,
    private val nowMs: () -> Long = System::currentTimeMillis,
) {
    private val session = UUID.randomUUID().toString()
    private val loading = Mutex()

    open suspend fun match(query: AmllMatchQuery): AmllMatchResult {
        val diagnosing = kotlin.coroutines.coroutineContext[ProviderDiagnosticContext.Key] != null
        fun invoke(stage: String, raw: String? = null, reset: Boolean = false, last: Boolean = false,
            score: Int = 0, value: String? = null) = NativeApi.amll(session = session, stage = stage, songId = query.songId, title = query.title,
            artist = query.artist, album = query.album, duration = query.durationSec?.takeIf { it.isFinite() && it > 0 }, now = nowMs(), diagnosing = diagnosing,
            bypass = query.bypassNegativeCache, raw = raw, reset = reset, last = last, score = score, value = value)
        val reply = hostAttempt({
            var plan = invoke("match")
            if (plan.index) loading.withLock {
                if (invoke("match").index) {
                    // 分批传送大索引，每批都在完整的 JSON 行之间切分。
                    val text = indexRepository.loadFromNetwork()
                    var start = 0
                    do {
                        val end = text.indexOf('\n', start + 128 * 1024).let { if (it < 0) text.length else it + 1 }
                        invoke("index", text.substring(start, end), start == 0, end == text.length)
                    start = end
                    } while (start < text.length)
                }
                plan = invoke("match")
            }
            if (plan.url.isEmpty()) plan else {
                val text = http.getText(plan.url, emptyMap(), 12L)
                invoke("fetched", text, score = plan.score, value = plan.file)
            }
        }) { _ ->
            invoke("failed")
        }
        reply.reason?.let { return AmllMatchResult.Fail(AmllFailReason.valueOf(it)) }
        if (reply.ttml.isEmpty()) return AmllMatchResult.Fail(AmllFailReason.PARSE)
        return AmllMatchResult.Ok(reply.ttml, reply.file, reply.score, MatchConfidence.HIGH)
    }
}
