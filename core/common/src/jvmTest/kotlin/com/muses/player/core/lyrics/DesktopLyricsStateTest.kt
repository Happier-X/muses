package com.muses.player.core.lyrics

import com.muses.player.core.lyrics.model.LyricLine
import com.muses.player.core.lyrics.model.LyricSyllable
import com.muses.player.core.lyrics.model.LyricTimingKind
import com.muses.player.core.lyrics.model.LyricsDocument
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Test

class DesktopLyricsStateTest {
    @Test fun 只有真实逐字文档标记为精确歌词() {
        val line = LyricLine(1000, text = "你好", syllables = listOf(LyricSyllable("你好", 1000, 2000)))
        assertEquals(true, LyricsDocument(listOf(line)).hasPreciseDesktopLyrics())
        assertEquals(false, LyricsDocument(listOf(line.copy(timingKind = LyricTimingKind.LineSynchronized))).hasPreciseDesktopLyrics())
    }

    @Test fun 传输快照保留歌词精度且排除其他歌曲() {
        val line = LyricLine(1250, text = "测试", syllables = listOf(LyricSyllable("测试", 1250, 2000)))
        val doc = LyricsDocument(listOf(line))
        val service = DesktopLyricsSnapshot("新歌", document = doc)
        assertEquals(0, service.encodeForPlayback("另一首歌").size)
        val payload = service.encodeForPlayback("新歌").decodeToString()
        assertEquals(service, Json.decodeFromString(DesktopLyricsSnapshot.serializer(), payload))
        assertEquals(false, payload.contains("timingKind"))
        val plain = line.copy(timingKind = LyricTimingKind.LineSynchronized)
        val next = service.copy(document = LyricsDocument(listOf(plain)))
        assertEquals(true, next.encodeForPlayback("新歌").decodeToString().contains("LineSynchronized"))
    }

    @Test fun 通知快照保留本地原文和格式() {
        val local = DesktopLyricsSnapshot(raw = "[00:01.25]本地歌词", format = "LRC")
        assertEquals("""{"raw":"[00:01.25]本地歌词","format":"LRC"}""", local.encodeForPlayback(null).decodeToString())
    }

    @Test fun 切歌清除旧文档() {
        val previous = DesktopLyricsState.snapshot.value
        try {
            DesktopLyricsState.publish(DesktopLyricsSnapshot("旧歌", document = LyricsDocument(listOf(LyricLine(0, text = "旧歌词")))))
            DesktopLyricsState.publish(DesktopLyricsSnapshot("新歌"))
            assertEquals(null, DesktopLyricsState.snapshot.value.document)
        } finally { DesktopLyricsState.publish(previous) }
    }
}
