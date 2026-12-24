package com.muses.player.core.lyrics

import com.muses.player.core.lyrics.model.LyricsDocument
import com.muses.player.core.lyrics.model.timedLyricsJson
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import com.muses.player.core.lyrics.model.LyricTimingKind
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow

/** 双端悬浮歌词复用播放页已解析的文档，不写库、不补充本地歌词。 */
data class DesktopLyricsSnapshot(
    val songId: String? = null,
    val title: String = "",
    val artist: String? = null,
    val document: LyricsDocument? = null,
    val raw: String? = null,
    val format: String? = null,
)

object DesktopLyricsState {
    private val mutable = MutableStateFlow(DesktopLyricsSnapshot())
    val snapshot = mutable.asStateFlow()
    fun publish(value: DesktopLyricsSnapshot) { mutable.value = value }
}

fun LyricsDocument.hasPreciseDesktopLyrics(): Boolean = lines.any {
    it.timingKind == LyricTimingKind.Precise && it.syllables.isNotEmpty()
}

private fun DesktopLyricsSnapshot.wire() = buildJsonObject {
    put("songId", songId)
    put("title", title)
    put("artist", artist)
    if (raw != null) {
        put("raw", raw)
        put("format", format)
    } else put("lines", timedLyricsJson(document?.lines.orEmpty()))
}

fun overlayPayload(id: String, shared: DesktopLyricsSnapshot, fallback: DesktopLyricsSnapshot) =
    buildJsonObject {
        put("songId", id)
        if (shared.songId == id) put("page", shared.wire())
        if (fallback.songId == id) put("service", fallback.wire())
    }.toString().encodeToByteArray()

/** 通知和车机仅需要逐行时间及原文，不传逐字和伴唱数据。 */
fun notificationPayload(document: LyricsDocument) = buildJsonObject {
    put("service", buildJsonObject {
        putJsonArray("lines") {
            document.lines.forEach { line ->
                add(buildJsonObject {
                    put("ms", line.timeMs)
                    put("text", line.text)
                })
            }
        }
    })
}.toString().encodeToByteArray()
