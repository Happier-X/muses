package com.muses.player.core.lyrics.provider

import com.muses.player.core.scrape.hostAttempt

import com.muses.player.core.scrape.NativeApi

import com.muses.player.core.lyrics.http.LyricsHttp
import com.muses.player.core.model.lyrics.*
import kotlinx.serialization.json.*

internal fun LyricStep.hit() = text.takeIf { it.isNotBlank() }?.let {
    OnlineLyricsProviderHit(text = it, format = format, translationText = translation)
}

internal suspend fun lookupLyrics(http: LyricsHttp, query: OnlineLyricsQuery, source: String): OnlineLyricsProviderHit? {
    var value = ""
    var stage = ""
    var raw = ""
    while (true) {
        val step = NativeApi.lyrics(source = source, value = value, ref = query.trackRef.takeIf { stage.isEmpty() },
            title = query.title, artist = query.artist, album = query.album, duration = query.durationSec?.takeIf { it.isFinite() && it > 0 }, stage = stage, raw = raw)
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
        raw = hostAttempt({
            http.getText(step.url, step.headers)
        }) { _ ->
            if (stage != "exact") return null
            ""
        }
    }
}
