package com.muses.player.core.media.playback

import com.muses.player.core.model.online.parseOnlineTrack
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

import com.muses.player.core.lyrics.DesktopLyricsState
import com.muses.player.core.lyrics.hasPreciseDesktopLyrics
import com.muses.player.core.lyrics.model.LyricsDocument
import com.muses.player.core.lyrics.model.storedLyricDocument
import com.muses.player.core.lyrics.parser.LxLyricParser
import com.muses.player.core.model.Song
import com.muses.player.core.model.online.OnlineTrackLyrics
import com.muses.player.core.model.online.OnlineTrackRef
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull

/** 播放服务独立加载在线歌词；页面已解析的文档优先，脚本缓存晚到时有限重试。 */
internal class OnlineSessionLyricsLoader(
    private val resolveLyrics: suspend (OnlineTrackRef) -> OnlineTrackLyrics?,
    private val matchLyrics: suspend (Song) -> LyricsDocument?,
    private val sharedLyrics: (String) -> LyricsDocument? = { id ->
        DesktopLyricsState.snapshot.value.takeIf { it.songId == id }?.document
    },
) {
    suspend fun load(song: Song, publish: suspend (LyricsDocument) -> Unit) {
        val ref = parseOnlineTrack(song.path) ?: return
        var selected = withContext(Dispatchers.Default) {
            storedLyricDocument(song.lyrics, song.lyricsFormat?.wire)
        }
        selected?.let { publish(it) }
        if (selected?.hasPreciseDesktopLyrics() == true) return
        fun precision(doc: LyricsDocument?) = doc?.let { if (it.hasPreciseDesktopLyrics()) "precise" else "line" }
        val delays = Json.decodeFromString<List<Long>>(HostApi.lyricPlanDelays())
        for ((attempt, wait) in delays.withIndex()) {
            if (wait > 0) delay(wait)
            val shared = sharedLyrics(song.id)?.takeIf { it.lines.isNotEmpty() }
            fun step(phase: String, script: LyricsDocument? = null, match: LyricsDocument? = null) =
                Step(Json.decodeFromString<JsonObject>(HostApi.lyricStep(attempt, precision(selected), precision(shared),
                    precision(script), precision(match), phase)))
            val first = step("shared")
            if (first.publish == "shared") {
                selected = requireNotNull(shared)
                publish(shared)
            }
            if (first.done) return
            val raw = optional(first.timeout) { resolveLyrics(ref) }
            val script = withContext(Dispatchers.Default) {
                raw?.let { LxLyricParser.parse(it.lyric, it.tlyric, it.rlyric, it.lxlyric) }
            }?.takeIf { it.lines.isNotEmpty() }
            val next = step("script", script)
            if (next.publish == "script") publish(requireNotNull(script))
            val match = if (next.match) optional(next.timeout) { matchLyrics(song) } else null
            val result = step("finish", script, match)
            selected = when (result.publish) {
                "selected" -> selected
                "matched" -> match
                else -> script
            }
            selected?.let { publish(it) }
            if (result.done) return
        }
    }

    private suspend fun <T> optional(timeout: Long, fetch: suspend () -> T?) = try {
        withTimeoutOrNull(timeout) { fetch() }
    } catch (e: CancellationException) { throw e }
    catch (_: Exception) { null }

    private class Step(doc: JsonObject) {
        val timeout = doc.getValue("timeout").jsonPrimitive.long
        val publish = doc["publish"]?.jsonPrimitive?.content
        val match = doc["match"]?.jsonPrimitive?.boolean == true
        val done = doc["done"]?.jsonPrimitive?.boolean == true
    }
}
