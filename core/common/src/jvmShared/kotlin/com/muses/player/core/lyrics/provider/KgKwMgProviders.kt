package com.muses.player.core.lyrics.provider

import com.muses.player.core.lyrics.http.LyricsHttp
import com.muses.player.core.model.lyrics.*
import com.muses.player.core.scrape.GoMetadata
import kotlinx.coroutines.CancellationException
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.*

@Serializable
internal data class LyricStep(
    val url: String = "", val headers: Map<String, String> = emptyMap(), val stage: String = "",
    val value: String = "", val songId: String = "", val format: OnlineLyricsFormat = OnlineLyricsFormat.LRC,
    val text: String = "", val translation: String? = null,
) {
    fun hit() = text.takeIf { it.isNotBlank() }?.let {
        OnlineLyricsProviderHit(text = it, format = format, translationText = translation)
    }
}

internal suspend fun lookupLyrics(http: LyricsHttp, query: OnlineLyricsQuery, source: String, id: String? = null): OnlineLyricsProviderHit? {
    var value = id
    var stage = ""
    var raw = ""
    while (true) {
        val step = Json.decodeFromString<LyricStep>(GoMetadata.call("lyrics") {
            put("source", source)
            put("value", value)
            if (source == "tx") put("songId", query.platformId("tx", "songid", "songId")?.toLongOrNull()?.toString())
            put("title", query.title)
            put("artist", query.artist)
            put("album", query.album)
            put("duration", query.durationSec?.takeIf { it.isFinite() && it > 0 })
            put("stage", stage)
            put("raw", raw)
        })
        when (step.stage) {
            "wyPrivate" -> {
                value = step.value
                raw = fetchWyEapiLyric(http, value.toLong())?.toString().orEmpty()
                stage = "wyBody"
                continue
            }
            "txPrivate" -> {
                value = step.value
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

suspend fun searchKgLyrics(http: LyricsHttp, query: OnlineLyricsQuery) =
    lookupLyrics(http, query, "kg", query.platformId("kg", "hash", "songmid", "id"))

suspend fun searchKwLyrics(http: LyricsHttp, query: OnlineLyricsQuery) =
    lookupLyrics(http, query, "kw", query.platformId("kw", "songmid", "songId", "id"))

suspend fun searchMgLyrics(http: LyricsHttp, query: OnlineLyricsQuery) =
    lookupLyrics(http, query, "mg", query.platformId("mg", "copyrightId", "songmid", "id"))
