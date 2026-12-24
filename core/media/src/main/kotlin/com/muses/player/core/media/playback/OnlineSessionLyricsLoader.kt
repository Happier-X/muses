package com.muses.player.core.media.playback

import com.muses.player.core.scrape.workflowRaw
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
        val ref = OnlineTrackRef.parse(song.path) ?: return
        var selected = withContext(Dispatchers.Default) {
            storedLyricDocument(song.lyrics, song.lyricsFormat?.wire)
        }
        selected?.let { publish(it) }
        if (selected?.hasPreciseDesktopLyrics() == true) return
        fun precision(doc: LyricsDocument?) = doc?.let { if (it.hasPreciseDesktopLyrics()) "precise" else "line" }
        val delays = Json.decodeFromString<List<Long>>(workflowRaw("lyricPlan") { put("cmd", "delays") })
        for ((attempt, wait) in delays.withIndex()) {
            if (wait > 0) delay(wait)
            sharedLyrics(song.id)?.takeIf { it.lines.isNotEmpty() }?.let {
                selected = it
                publish(it)
                if (it.hasPreciseDesktopLyrics()) return
            }
            val raw = try {
                withTimeoutOrNull(8000) { resolveLyrics(ref) }
            } catch (e: CancellationException) { throw e }
            catch (_: Exception) { null }
            val script = withContext(Dispatchers.Default) {
                raw?.let { LxLyricParser.parse(it.lyric, it.tlyric, it.rlyric, it.lxlyric) }
            }?.takeIf { it.lines.isNotEmpty() }
            if (selected == null && script != null && !script.hasPreciseDesktopLyrics()) publish(script)
            val matched = if (attempt == 0 && script?.hasPreciseDesktopLyrics() != true) try {
                withTimeoutOrNull(8000) { matchLyrics(song) }
            } catch (e: CancellationException) { throw e }
            catch (_: Exception) { null } else null
            selected = when (Json.decodeFromString<String>(workflowRaw("lyricPlan") {
                put("cmd", "select")
                put("selected", precision(selected))
                put("matched", precision(matched))
                put("script", precision(script))
            })) {
                "selected" -> selected
                "matched" -> matched
                else -> script
            }
            selected?.let { publish(it) }
            if (selected?.hasPreciseDesktopLyrics() == true) return
        }
    }
}
