package com.muses.player.core.lyrics

import com.muses.player.core.scrape.HostApi

import com.muses.player.core.lyrics.model.LyricsDocument
import com.muses.player.core.lyrics.model.LyricTimingKind
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow

/** 双端悬浮歌词复用播放页已解析的文档，不写库、不补充本地歌词。 */
object DesktopLyricsState {
    private val mutable = MutableStateFlow(DesktopLyricsSnapshot())
    val snapshot = mutable.asStateFlow()
    fun publish(value: DesktopLyricsSnapshot) { mutable.value = value }
}

fun LyricsDocument.hasPreciseDesktopLyrics(): Boolean = lines.any {
    it.timingKind == LyricTimingKind.Precise && it.syllables.isNotEmpty()
}

fun overlayPayload(id: String, shared: DesktopLyricsSnapshot, fallback: DesktopLyricsSnapshot) =
    HostApi.Media.lyricOverlay(id = id, page = shared.takeIf { it.songId == id }, service = fallback.takeIf { it.songId == id }).encodeToByteArray()

fun notificationPayload(document: LyricsDocument) = HostApi.Media.lyricNotification(document.lines).encodeToByteArray()
