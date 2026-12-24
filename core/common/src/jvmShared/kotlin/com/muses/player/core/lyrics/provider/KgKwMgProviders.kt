package com.muses.player.core.lyrics.provider

import com.muses.player.core.scrape.NativeApi

import com.muses.player.core.lyrics.http.LyricsHttp
import com.muses.player.core.model.lyrics.*
import kotlinx.coroutines.CancellationException
import kotlinx.serialization.json.*

internal fun LyricStep.hit() = text.takeIf { it.isNotBlank() }?.let {
    OnlineLyricsProviderHit(text = it, format = format, translationText = translation)
}

internal suspend fun lookupLyrics(http: LyricsHttp, query: OnlineLyricsQuery, source: String): OnlineLyricsProviderHit? {
    var value = ""
    var stage = ""
    var raw = ""
    while (true) {
        val step = NativeApi.lyrics(source, value, query.trackRef.takeIf { stage.isEmpty() },
            query.title, query.artist, query.album, query.durationSec?.takeIf { it.isFinite() && it > 0 }, stage, raw)
        if (step.value.isNotEmpty()) value = step.value
        when (step.stage) {
            "wyPrivate" -> {
                raw = fetchWyEapiLyric(http, value.toLong())?.toString().orEmpty()
                stage = "wyBody"
                continue
            }
            "txPrivate" -> {
                fetchTxQrc(http, step.songId.toLong())?.let {
                    return OnlineLyricsProviderHit(text = it, format = OnlineLyricsFormat.QRC)
                }
                stage = "txFallback"
                raw = ""
                continue
            }
        }
        if (step.url.isEmpty()) return step.hit()
        stage = step.stage
        raw = try {
            http.getText(step.url, step.headers)
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            if (stage != "exact") return null
            ""
        }
    }
}
