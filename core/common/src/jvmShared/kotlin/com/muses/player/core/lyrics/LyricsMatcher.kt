package com.muses.player.core.lyrics

import com.muses.player.core.scrape.workflow
import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

import com.muses.player.core.model.lyrics.*
import com.muses.player.core.model.lyrics.OnlineLyricsMatchResult
import com.muses.player.core.model.lyrics.OnlineLyricsQuery
import com.muses.player.core.lyrics.amll.AmllTtmlDbClient

/**
 * 在线歌词编排（规格书 = src/features/lyrics/match.ts matchOnlineLyrics）：
 * amll TTML 优先 → 可插拔 fallback（平台五源 → LRCLIB）串行，任一命中即停。
 * 不写库；由调用方写入播放状态。
 */
class LyricsMatcher(
    private val amllClient: AmllTtmlDbClient,
    private val fallbackProviders: List<LyricsProvider>,
) {

    suspend fun match(query: OnlineLyricsQuery): OnlineLyricsMatchResult {
        val order = workflow<List<Int>>("lyricPlan") {
            put("cmd", "plan")
            put("title", query.title)
            put("songId", query.songId)
            put("platform", query.trackRef?.platform)
            put("providers", payload(fallbackProviders.map { it.id.wire }))
        }
        var amllFailure: AmllFailReason? = null
        var network = false
        for (index in order) {
            if (index == -1) {
                val request = AmllMatchQuery(query.songId.trim(), query.title.trim(), query.artist, query.album, query.durationSec)
                when (val result = amllClient.match(request)) {
                    is AmllMatchResult.Ok -> return OnlineLyricsMatchResult.Ok(result.ttml,
                        OnlineLyricsFormat.TTML, OnlineLyricsSource.AMLL, confidence = result.confidence)
                    is AmllMatchResult.Fail -> amllFailure = result.reason
                }
                continue
            }
            val provider = fallbackProviders[index]
            val hit = try { provider.searchLyrics(query) }
            catch (e: kotlinx.coroutines.CancellationException) { throw e }
            catch (_: Exception) {
                if (amllFailure != null) network = true
                continue
            } ?: continue
            val result = workflow<OnlineLyricsProviderHit?>("lyricPlan") {
                put("cmd", "hit")
                put("native", amllFailure == null)
                put("hit", payload(hit))
            } ?: continue
            return OnlineLyricsMatchResult.Ok(result.text, result.format, provider.id, result.translationText)
        }
        return OnlineLyricsMatchResult.Fail(workflow("lyricPlan") {
            put("cmd", "failure")
            put("network", network)
            put("empty", fallbackProviders.isEmpty())
            put("reason", amllFailure?.name)
        })
    }
}
